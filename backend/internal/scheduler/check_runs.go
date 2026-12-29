package scheduler

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

const maxObservedCheckRuns = 50

func cloneCheckRuns(in []domain.CheckRunSummary) []domain.CheckRunSummary {
	if len(in) == 0 {
		return nil
	}
	out := make([]domain.CheckRunSummary, len(in))
	copy(out, in)
	return out
}

type checkRunCollector struct {
	items     []domain.CheckRunSummary
	seenNames map[string]struct{}
	seenURLs  map[string]struct{}
}

func (c *checkRunCollector) add(entry domain.CheckRunSummary) bool {
	if len(c.items) >= maxObservedCheckRuns {
		return false
	}
	name := strings.TrimSpace(entry.Name)
	if name == "" {
		return true
	}
	key := strings.ToLower(name)
	if _, dup := c.seenNames[key]; dup {
		return true
	}
	if u := strings.TrimSpace(entry.URL); u != "" {
		if _, dup := c.seenURLs[u]; dup {
			return true
		}
		c.seenURLs[u] = struct{}{}
	}
	c.seenNames[key] = struct{}{}
	entry.Name = name
	entry.URL = strings.TrimSpace(entry.URL)
	c.items = append(c.items, entry)
	return len(c.items) < maxObservedCheckRuns
}

// buildCheckRunsSnapshot combines Actions run jobs and commit statuses already fetched during
// CI evaluation into a deduplicated, deterministically sorted check-run matrix.
func buildCheckRunsSnapshot(
	ctx context.Context,
	client forge.Client,
	owner, repo string,
	statuses []forge.CommitStatus,
	prRuns []forge.ActionRun,
	eff domain.EffectivePolicy,
	now time.Time,
) []domain.CheckRunSummary {
	if len(statuses) == 0 && len(prRuns) == 0 {
		return nil
	}
	col := &checkRunCollector{
		items:     make([]domain.CheckRunSummary, 0, len(statuses)+len(prRuns)),
		seenNames: make(map[string]struct{}),
		seenURLs:  make(map[string]struct{}),
	}
	collectActionRunChecks(ctx, client, owner, repo, prRuns, eff, now, col)
	collectCommitStatusChecks(statuses, eff, now, col)

	sort.SliceStable(col.items, func(i, j int) bool {
		ri, rj := checkRunSortRank(col.items[i]), checkRunSortRank(col.items[j])
		if ri != rj {
			return ri < rj
		}
		return strings.ToLower(col.items[i].Name) < strings.ToLower(col.items[j].Name)
	})
	return col.items
}

func collectActionRunChecks(
	ctx context.Context,
	client forge.Client,
	owner, repo string,
	prRuns []forge.ActionRun,
	eff domain.EffectivePolicy,
	now time.Time,
	col *checkRunCollector,
) {
	for _, run := range prRuns {
		if len(col.items) >= maxObservedCheckRuns {
			return
		}
		if !collectSingleActionRunChecks(ctx, client, owner, repo, run, eff, now, col) {
			return
		}
	}
}

func collectSingleActionRunChecks(
	ctx context.Context,
	client forge.Client,
	owner, repo string,
	run forge.ActionRun,
	eff domain.EffectivePolicy,
	now time.Time,
	col *checkRunCollector,
) bool {
	var jobs []forge.ActionJob
	if client != nil && run.ID > 0 {
		if fetched, err := client.ListActionRunJobs(ctx, owner, repo, run.ID); err == nil {
			jobs = fetched
		}
	}
	if len(jobs) == 0 {
		name := strings.TrimSpace(run.Path)
		if name == "" {
			name = fmt.Sprintf("workflow-run-%d", run.ID)
		}
		return col.add(domain.CheckRunSummary{
			Name:        name,
			Status:      normalizeCheckStatus(run.Status),
			Conclusion:  strings.ToLower(strings.TrimSpace(run.Conclusion)),
			URL:         run.HTMLURL,
			Quarantined: isQuarantinedActionRun(eff, run, now) || eff.IsCheckQuarantined(name, now),
		})
	}
	runQuarantined := isQuarantinedActionRun(eff, run, now)
	for _, job := range jobs {
		name := strings.TrimSpace(job.Name)
		if name == "" {
			name = fmt.Sprintf("job-%d", job.ID)
		}
		if !col.add(domain.CheckRunSummary{
			Name:        name,
			Status:      normalizeCheckStatus(job.Status),
			Conclusion:  strings.ToLower(strings.TrimSpace(job.Conclusion)),
			URL:         job.HTMLURL,
			StartedAt:   job.StartedAt,
			CompletedAt: job.CompletedAt,
			RunnerName:  strings.TrimSpace(job.RunnerName),
			Quarantined: eff.IsCheckQuarantined(name, now) || runQuarantined,
		}) {
			return false
		}
	}
	return true
}

func collectCommitStatusChecks(
	statuses []forge.CommitStatus,
	eff domain.EffectivePolicy,
	now time.Time,
	col *checkRunCollector,
) {
	for _, st := range statuses {
		status, conclusion := mapCommitStatusToCheckRun(st.Status)
		if !col.add(domain.CheckRunSummary{
			Name:        st.Context,
			Status:      status,
			Conclusion:  conclusion,
			URL:         st.TargetURL,
			Quarantined: eff.IsCheckQuarantined(st.Context, now),
		}) {
			return
		}
	}
}

func normalizeCheckStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "completed", "success", "failure", "error":
		return "completed"
	case "in_progress", "running":
		return "in_progress"
	case "queued", "waiting":
		return "queued"
	default:
		return "pending"
	}
}

func mapCommitStatusToCheckRun(raw string) (status, conclusion string) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "success":
		return "completed", "success"
	case "failure", "error":
		return "completed", "failure"
	case "warning":
		return "completed", "neutral"
	case "pending":
		return "in_progress", ""
	default:
		return "pending", ""
	}
}

func checkRunSortRank(c domain.CheckRunSummary) int {
	if isFailedConclusion(c.Conclusion) {
		return 0
	}
	if c.Status == "in_progress" || c.Status == "queued" || c.Status == "pending" {
		return 1
	}
	if c.Conclusion == "success" {
		return 2
	}
	return 3
}

// ListOpenPulls returns currently open pull requests from the configured forge for owner/repo.
func (e *Engine) ListOpenPulls(ctx context.Context, owner, repo string) ([]forge.PullRequest, error) {
	if e == nil || e.forge == nil {
		return nil, domain.ErrNotFound
	}
	return e.forge.ListOpenPulls(ctx, owner, repo)
}

// ManualSetPriorityWeight updates a queued PR's scheduling priority by explicit weight (0..1000)
// and/or named tier (urgent, high, normal, low).
func (e *Engine) ManualSetPriorityWeight(
	ctx context.Context,
	owner, repo string,
	prNumber int,
	weight *int,
	tier string,
) error {
	resolvedWeight, priorityLabel, err := resolvePriorityWeightAndLabel(weight, tier)
	if err != nil {
		return err
	}

	fullName := owner + "/" + repo
	mu := e.repoMutex(fullName)
	mu.Lock()
	defer mu.Unlock()

	item, err := e.store.GetOpenQueueItem(ctx, fullName, prNumber)
	if err != nil {
		return err
	}
	if item == nil {
		return domain.ErrNotFound
	}
	item.PriorityWeight = resolvedWeight
	item.PriorityLabel = priorityLabel
	item.UpdatedAt = e.now()
	if err := e.store.UpdateQueueItem(ctx, *item); err != nil {
		return err
	}
	_ = e.store.AppendEvent(ctx, domain.AuditEvent{
		RepoFullName: fullName,
		PRNumber:     prNumber,
		Kind:         string(domain.QueueEventPRCommand),
		HeadSHA:      item.HeadSHA,
		Actor:        auth.ActorUsername(ctx),
		Message:      fmt.Sprintf("Updated PR #%d priority weight to %d (%s)", prNumber, resolvedWeight, priorityLabel),
	})
	e.NotifyRepo(owner, repo)
	return nil
}

func resolvePriorityWeightAndLabel(weight *int, tier string) (int, string, error) {
	trimmedTier := strings.TrimSpace(tier)
	if weight == nil && trimmedTier == "" {
		return 0, "", fmt.Errorf("%w: priority weight or tier is required", domain.ErrInvalidPolicy)
	}
	resolvedWeight := 0
	priorityLabel := ""
	if trimmedTier != "" {
		w, normTier, err := parsePriorityTier(trimmedTier)
		if err != nil {
			return 0, "", fmt.Errorf("%w: %w", domain.ErrInvalidPolicy, err)
		}
		resolvedWeight = w
		priorityLabel = "priority/" + normTier
	}
	if weight != nil {
		if *weight < 0 || *weight > 1000 {
			return 0, "", fmt.Errorf("%w: priority weight must be between 0 and 1000", domain.ErrInvalidPolicy)
		}
		resolvedWeight = *weight
		if priorityLabel == "" {
			priorityLabel = inferPriorityLabelFromWeight(resolvedWeight)
		}
	}
	return resolvedWeight, priorityLabel, nil
}

func inferPriorityLabelFromWeight(weight int) string {
	switch {
	case weight <= 0:
		return "priority/urgent"
	case weight <= 10:
		return "priority/high"
	case weight >= 80:
		return "priority/low"
	default:
		return "priority/normal"
	}
}
