package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
)

type mergeConflictEventDetails struct {
	Schema        int      `json:"schema"`
	Type          string   `json:"type"`
	BatchRef      string   `json:"batch_ref,omitempty"`
	BaseBranch    string   `json:"base_branch"`
	ConflictFiles []string `json:"conflict_files"`
	RawReason     string   `json:"raw_reason"`
}

func marshalMergeConflictDetails(batchRef, baseBranch string, conflictFiles []string, rawReason, fallbackReason string) string {
	files := conflictFiles
	if files == nil {
		files = []string{}
	}
	raw := strings.TrimSpace(rawReason)
	if raw == "" {
		raw = strings.TrimSpace(fallbackReason)
	}
	payload := mergeConflictEventDetails{
		Schema:        1,
		Type:          "merge_conflict",
		BatchRef:      strings.TrimSpace(batchRef),
		BaseBranch:    strings.TrimSpace(baseBranch),
		ConflictFiles: files,
		RawReason:     raw,
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	return string(b)
}

func formatMergeConflictEventMessage(candidateRef, baseBranch string, conflictFiles []string) (msg, msgKey string, msgParams map[string]string) {
	if len(conflictFiles) > 0 {
		fileCount := strconv.Itoa(len(conflictFiles))
		noun := "files"
		if len(conflictFiles) == 1 {
			noun = "file"
		}
		return fmt.Sprintf("Merge conflict against `%s` (%d %s) during %s", baseBranch, len(conflictFiles), noun, candidateRef),
			"event_msg.ejected_merge_conflict",
			map[string]string{
				"ref":        candidateRef,
				"base":       baseBranch,
				"file_count": fileCount,
				"first_file": conflictFiles[0],
			}
	}
	return fmt.Sprintf("Merge conflict against `%s` during %s", baseBranch, candidateRef),
		"event_msg.ejected_merge_conflict_generic",
		map[string]string{
			"ref":  candidateRef,
			"base": baseBranch,
		}
}

func formatMergeConflictCommentReason(candidateRef, baseBranch string, conflictFiles []string, reason string) string {
	if len(conflictFiles) > 0 {
		noun := "files"
		if len(conflictFiles) == 1 {
			noun = "file"
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "Merge conflict during %s against `%s` (%d %s). Please rebase/merge `%s` locally.\n\n**Conflicting files**:", candidateRef, baseBranch, len(conflictFiles), noun, baseBranch)
		for _, f := range conflictFiles {
			fmt.Fprintf(&sb, "\n- `%s`", f)
		}
		return sb.String()
	}
	if trimmed := strings.TrimSpace(reason); trimmed != "" {
		return fmt.Sprintf("Merge conflict during %s against `%s`: %s. Please rebase/merge `%s` locally.", candidateRef, baseBranch, trimmed, baseBranch)
	}
	return fmt.Sprintf("Merge conflict during %s against `%s`. Please rebase/merge `%s` locally.", candidateRef, baseBranch, baseBranch)
}

func (e *Engine) transitionLocalized(
	ctx context.Context,
	item *domain.QueueItem,
	next domain.QueueState,
	kind domain.QueueEventKind,
	msg, msgKey string,
	msgParams map[string]string,
) bool {
	return e.transitionLocalizedWithDetails(ctx, item, next, kind, msg, msgKey, msgParams, "")
}

func (e *Engine) transitionLocalizedWithDetails(
	ctx context.Context,
	item *domain.QueueItem,
	next domain.QueueState,
	kind domain.QueueEventKind,
	msg, msgKey string,
	msgParams map[string]string,
	detailsJSON string,
) bool {
	prev := item.State
	now := e.now()
	item.State = next
	item.StateEnteredAt = now
	item.UpdatedAt = now
	if next.IsTerminal() {
		item.CompletedAt = now
		if next == domain.StateMerged {
			e.invalidateETACache(item.RepoFullName)
		}
		_ = e.store.ReplaceCrossRepoDependencies(ctx, item.RepoFullName, item.PRNumber, nil)
	}
	if err := e.store.UpdateQueueItem(ctx, *item); err != nil {
		e.logger.Error("update queue item transition failed", "repo", item.RepoFullName, "pr", item.PRNumber, "next", next, "error", err)
		return false
	}
	_ = e.store.AppendEvent(ctx, domain.AuditEvent{
		RepoFullName:  item.RepoFullName,
		PRNumber:      item.PRNumber,
		Kind:          string(kind),
		FromState:     string(prev),
		ToState:       string(next),
		HeadSHA:       item.HeadSHA,
		Actor:         auth.ActorUsername(ctx),
		Message:       msg,
		MessageKey:    msgKey,
		MessageParams: domain.CloneMessageParams(msgParams),
		DetailsJSON:   detailsJSON,
		CreatedAt:     now,
	})
	e.publishTransitionCommitStatus(ctx, *item, next, msg)
	if next.IsTerminal() && e.prStatuses != nil {
		if owner, repo, ok := splitRepoFullName(item.RepoFullName); ok {
			eff := e.policy.EffectiveLocal(owner, repo, item.BaseBranch)
			if e.prStatusEnabledForRepo(eff, item.RepoFullName) {
				e.prStatuses.submit(*item, nil, "", now, 0)
			}
		}
	}
	return true
}

func setItemLastError(item *domain.QueueItem, msg, key string, params map[string]string) {
	item.LastError = msg
	item.LastErrorKey = key
	item.LastErrorParams = domain.CloneMessageParams(params)
}

func clearItemLastError(item *domain.QueueItem) {
	item.LastError = ""
	item.LastErrorKey = ""
	item.LastErrorParams = nil
}

func setBatchLastError(batch *domain.QueueBatch, msg, key string, params map[string]string) {
	batch.LastError = msg
	batch.LastErrorKey = key
	batch.LastErrorParams = domain.CloneMessageParams(params)
}

func clearBatchLastError(batch *domain.QueueBatch) {
	batch.LastError = ""
	batch.LastErrorKey = ""
	batch.LastErrorParams = nil
}

func rawDetailParams(detail string) map[string]string {
	return map[string]string{"detail": detail}
}

func (e *Engine) ejectLocalized(
	ctx context.Context,
	owner, repo string,
	eff domain.EffectivePolicy,
	item domain.QueueItem,
	category domain.EjectCategory,
	reason, reasonKey string,
	reasonParams map[string]string,
	ciURL string,
) bool {
	return e.ejectLocalizedWithDetails(ctx, owner, repo, eff, item, category, reason, reasonKey, reasonParams, ciURL, "")
}

func (e *Engine) ejectLocalizedWithDetails(
	ctx context.Context,
	owner, repo string,
	eff domain.EffectivePolicy,
	item domain.QueueItem,
	category domain.EjectCategory,
	reason, reasonKey string,
	reasonParams map[string]string,
	ciURL, detailsJSON string,
) bool {
	return e.ejectLocalizedWithCommentAndDetails(ctx, owner, repo, eff, item, category, reason, reasonKey, reasonParams, "", ciURL, detailsJSON)
}

func (e *Engine) ejectLocalizedWithCommentAndDetails(
	ctx context.Context,
	owner, repo string,
	eff domain.EffectivePolicy,
	item domain.QueueItem,
	category domain.EjectCategory,
	reason, reasonKey string,
	reasonParams map[string]string,
	commentReason, ciURL, detailsJSON string,
) bool {
	setItemLastError(&item, reason, reasonKey, reasonParams)
	return e.ejectWithPreparedError(ctx, owner, repo, eff, item, category, reason, commentReason, ciURL, detailsJSON)
}

func (e *Engine) recordUnconfirmedMergeLocalized(
	ctx context.Context,
	item *domain.QueueItem,
	reason, key string,
	params map[string]string,
) {
	if item.LastError == reason && item.LastErrorKey == key {
		return
	}
	setItemLastError(item, reason, key, params)
	item.UpdatedAt = e.now()
	if err := e.store.UpdateQueueItem(ctx, *item); err != nil {
		e.logger.Warn("record unconfirmed merge failed", "repo", item.RepoFullName, "pr", item.PRNumber, "error", err)
	}
}
