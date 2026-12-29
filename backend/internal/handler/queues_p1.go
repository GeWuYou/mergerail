package handler

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/store"
)

// HoldQueueItem places a PR on hold and removes it from active queue scheduling.
func (s *Server) HoldQueueItem(ctx context.Context, request generated.HoldQueueItemRequestObject) (generated.HoldQueueItemResponseObject, error) {
	ctx = requestContext(ctx)
	if _, err := s.authorizeRepo(ctx, auth.CapQueuesOperate, request.Owner+"/"+request.Repo); err != nil {
		return nil, err
	}
	if err := s.engine.ManualHold(ctx, request.Owner, request.Repo, request.Pr); err != nil {
		switch {
		case errors.Is(err, domain.ErrNotFound):
			return generated.HoldQueueItem404JSONResponse{Code: "not_found", Message: err.Error()}, nil
		case errors.Is(err, domain.ErrPRNotOpen), errors.Is(err, domain.ErrVersionConflict):
			return generated.HoldQueueItem409JSONResponse{Code: "conflict", Message: err.Error()}, nil
		default:
			return nil, err
		}
	}
	return generated.HoldQueueItem200JSONResponse{
		Ok:      true,
		Message: fmt.Sprintf("Placed PR #%d on hold", request.Pr),
	}, nil
}

// UnholdQueueItem removes hold labels from a PR and resumes merge queue eligibility.
func (s *Server) UnholdQueueItem(ctx context.Context, request generated.UnholdQueueItemRequestObject) (generated.UnholdQueueItemResponseObject, error) {
	ctx = requestContext(ctx)
	if _, err := s.authorizeRepo(ctx, auth.CapQueuesOperate, request.Owner+"/"+request.Repo); err != nil {
		return nil, err
	}
	if err := s.engine.ManualUnhold(ctx, request.Owner, request.Repo, request.Pr); err != nil {
		switch {
		case errors.Is(err, domain.ErrNotFound):
			return generated.UnholdQueueItem404JSONResponse{Code: "not_found", Message: err.Error()}, nil
		case errors.Is(err, domain.ErrPRNotOpen):
			return generated.UnholdQueueItem409JSONResponse{Code: "conflict", Message: err.Error()}, nil
		default:
			return nil, err
		}
	}
	return generated.UnholdQueueItem200JSONResponse{
		Ok:      true,
		Message: fmt.Sprintf("Removed hold labels from PR #%d", request.Pr),
	}, nil
}

// DequeueQueueItem cleanly dequeues a PR without stamping the failed label.
func (s *Server) DequeueQueueItem(ctx context.Context, request generated.DequeueQueueItemRequestObject) (generated.DequeueQueueItemResponseObject, error) {
	ctx = requestContext(ctx)
	if _, err := s.authorizeRepo(ctx, auth.CapQueuesOperate, request.Owner+"/"+request.Repo); err != nil {
		return nil, err
	}
	reason := ""
	if request.Body != nil && request.Body.Reason != nil {
		reason = strings.TrimSpace(*request.Body.Reason)
	}
	if err := s.engine.ManualDequeue(ctx, request.Owner, request.Repo, request.Pr, reason); err != nil {
		switch {
		case errors.Is(err, domain.ErrNotFound):
			return generated.DequeueQueueItem404JSONResponse{Code: "not_found", Message: err.Error()}, nil
		case errors.Is(err, domain.ErrVersionConflict):
			return generated.DequeueQueueItem409JSONResponse{Code: "conflict", Message: err.Error()}, nil
		default:
			return nil, err
		}
	}
	return generated.DequeueQueueItem200JSONResponse{
		Ok:      true,
		Message: fmt.Sprintf("Dequeued PR #%d from merge queue", request.Pr),
	}, nil
}

// ListRepoStacks lists active auto-discovered stacked PR chains for owner/repo.
func (s *Server) ListRepoStacks(ctx context.Context, request generated.ListRepoStacksRequestObject) (generated.ListRepoStacksResponseObject, error) {
	ctx = requestContext(ctx)
	fullName := forge.JoinRepoPath(request.Owner, request.Repo)
	if _, err := s.authorizeRepo(ctx, auth.CapQueuesRead, fullName); err != nil {
		return nil, err
	}
	stacks, err := s.store.ListPRStacksByRepo(ctx, fullName)
	if err != nil {
		return nil, err
	}
	out := make([]generated.PRStack, 0, len(stacks))
	for _, st := range stacks {
		members := append([]int(nil), st.MemberPRs...)
		if members == nil {
			members = []int{}
		}
		out = append(out, generated.PRStack{
			ID:             st.ID,
			RepoFullName:   st.RepoFullName,
			RootBaseBranch: st.RootBaseBranch,
			TipPrNumber:    st.TipPRNumber,
			MemberPrs:      members,
			State:          st.State,
			CreatedAt:      st.CreatedAt,
			UpdatedAt:      st.UpdatedAt,
		})
	}
	return generated.ListRepoStacks200JSONResponse{
		RepoFullName: fullName,
		Stacks:       out,
	}, nil
}

func toQuarantinedChecksDTO(src []domain.QuarantinedCheck) *[]generated.QuarantinedCheck {
	if len(src) == 0 {
		return nil
	}
	out := make([]generated.QuarantinedCheck, 0, len(src))
	for _, q := range src {
		var exp *time.Time
		if q.ExpiresAt != nil && !q.ExpiresAt.IsZero() {
			t := q.ExpiresAt.UTC()
			exp = &t
		}
		out = append(out, generated.QuarantinedCheck{
			Name:      q.Name,
			Reason:    strPtrOrNil(q.Reason),
			ExpiresAt: exp,
		})
	}
	return &out
}

func fromQuarantinedChecksDTO(src *[]generated.QuarantinedCheck) []domain.QuarantinedCheck {
	if src == nil || len(*src) == 0 {
		return nil
	}
	out := make([]domain.QuarantinedCheck, 0, len(*src))
	for _, q := range *src {
		item := domain.QuarantinedCheck{Name: strings.TrimSpace(q.Name)}
		if q.Reason != nil {
			item.Reason = strings.TrimSpace(*q.Reason)
		}
		if q.ExpiresAt != nil && !q.ExpiresAt.IsZero() {
			t := q.ExpiresAt.UTC()
			item.ExpiresAt = &t
		}
		out = append(out, item)
	}
	return out
}

func deriveQueueItemHoldState(it domain.QueueItem) (bool, string) {
	msg := strings.TrimSpace(it.LastError)
	if msg == "" {
		return false, ""
	}
	lower := strings.ToLower(msg)
	switch {
	case strings.HasPrefix(lower, "placed on hold"),
		strings.HasPrefix(lower, "held for retry"),
		strings.HasPrefix(lower, "held:"):
		return true, msg
	default:
		return false, ""
	}
}

func (s *Server) resolveQueueItemHoldDiagnostics(ctx context.Context, item domain.QueueItem) (bool, string) {
	held, reason := deriveQueueItemHoldState(item)
	if s.store == nil {
		return held, reason
	}
	events, _, err := s.store.ListEvents(ctx, store.EventFilter{
		RepoFullName: item.RepoFullName,
		PRNumber:     item.PRNumber,
		Kind:         string(domain.QueueEventPRCommand),
		Limit:        10,
	})
	if err != nil {
		return held, reason
	}
	refTime := item.UpdatedAt
	if !item.CompletedAt.IsZero() && item.CompletedAt.After(refTime) {
		refTime = item.CompletedAt
	}
	for _, ev := range events {
		if !refTime.IsZero() && ev.CreatedAt.Before(refTime) {
			break
		}
		switch ev.MessageKey {
		case "event_msg.pr_command_unhold":
			return false, ""
		case "event_msg.pr_command_hold":
			if strings.TrimSpace(ev.Message) != "" {
				return true, strings.TrimSpace(ev.Message)
			}
			return true, reason
		}
	}
	return held, reason
}

func (s *Server) toQueueItemDTO(it domain.QueueItem, ciTimeoutMin int) generated.QueueItem {
	deps := append([]int(nil), it.DependsOn...)
	if deps == nil {
		deps = []int{}
	}
	entered := it.StateEnteredAt
	var ejectCat *generated.EjectCategory
	if it.EjectCategory != "" {
		c := generated.EjectCategory(it.EjectCategory)
		ejectCat = &c
	}
	var autoResolveCount *int
	if it.AutoResolveCount > 0 {
		autoResolveCount = intPtr(it.AutoResolveCount)
	}
	held, holdReason := deriveQueueItemHoldState(it)
	return generated.QueueItem{
		ID:                  it.ID,
		RepoFullName:        it.RepoFullName,
		PrNumber:            it.PRNumber,
		BaseBranch:          it.BaseBranch,
		Lane:                strPtrOrNil(it.Lane),
		HeadBranch:          it.HeadBranch,
		HeadSha:             it.HeadSHA,
		BaseSha:             strPtrOrNil(it.BaseSHA),
		Title:               it.Title,
		Author:              strPtrOrNil(it.Author),
		HTMLURL:             strPtrOrNil(s.rewritePublicURL(it.HTMLURL)),
		State:               generated.QueueState(it.State),
		PriorityWeight:      it.PriorityWeight,
		PriorityLabel:       strPtrOrNil(it.PriorityLabel),
		DependsOn:           &deps,
		AuthorPushCount:     intPtr(it.AuthorPushCount),
		ConflictCheckCount:  intPtr(it.ConflictCheckCount),
		AutoResolveCount:    autoResolveCount,
		BranchUpdateCount:   intPtr(it.BranchUpdateCount),
		PreemptionCount:     intPtr(it.PreemptionCount),
		BatchID:             strPtrOrNil(it.BatchID),
		ForceSerial:         boolPtr(it.ForceSerial),
		EjectCategory:       ejectCat,
		CiTimeoutMin:        intPtr(ciTimeoutMin),
		LastError:           strPtrOrNil(it.LastError),
		LastErrorKey:        strPtrOrNil(it.LastErrorKey),
		LastErrorParams:     localizedParamsPtr(it.LastErrorParams),
		LastCiSummary:       strPtrOrNil(it.LastCISummary),
		LastCiSummaryKey:    strPtrOrNil(it.LastCISummaryKey),
		LastCiSummaryParams: localizedParamsPtr(it.LastCISummaryParams),
		LastCiURL:           strPtrOrNil(s.rewritePublicURL(it.LastCIURL)),
		EnqueuedAt:          it.EnqueuedAt,
		PromotedAt:          timePtrOrNil(it.PromotedAt),
		CiStartedAt:         timePtrOrNil(it.CIStartedAt),
		StateEnteredAt:      &entered,
		UpdatedAt:           it.UpdatedAt,
		Held:                boolPtr(held),
		HoldReason:          strPtrOrNil(holdReason),
	}
}
