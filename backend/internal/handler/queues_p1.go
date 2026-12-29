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
