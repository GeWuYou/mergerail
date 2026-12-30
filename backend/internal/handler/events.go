package handler

import (
	"context"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/pagination"
	"github.com/GeWuYou/mergerail/internal/store"
)

// ListEvents returns paginated queue audit events filtered by repository, kind, PR, and time bounds.
func (s *Server) ListEvents(ctx context.Context, request generated.ListEventsRequestObject) (generated.ListEventsResponseObject, error) {
	actor, err := s.authorize(ctx, auth.CapEventsRead)
	if err != nil {
		return nil, err
	}
	reqCtx := requestContext(ctx)
	filter, badPath, badMsg := parseEventFilter(request.Params)
	if badMsg != "" {
		return generated.ListEvents400JSONResponse(invalidSortParamResponse(reqCtx, badPath, badMsg)), nil
	}
	filter.AllowedRepos = actor.AllowedRepos
	filterHash := hashEventFilter(filter)

	secret := s.cursorHMACSecret(reqCtx)
	if request.Params.Cursor != nil && strings.TrimSpace(*request.Params.Cursor) != "" {
		if filter.Offset > 0 {
			return generated.ListEvents400JSONResponse(cursorErrorResponse(reqCtx, pagination.ErrInvalidCursor)), nil
		}
		pos, cErr := pagination.DecodeCursor(secret, *request.Params.Cursor, "events", filterHash)
		if cErr != nil {
			return generated.ListEvents400JSONResponse(cursorErrorResponse(reqCtx, cErr)), nil
		}
		if filter.SortBy != "time" || filter.SortDir != "desc" {
			return generated.ListEvents400JSONResponse(cursorErrorResponse(reqCtx, pagination.ErrInvalidCursor)), nil
		}
		filter.CursorCreatedAt = pos.CreatedAt
		filter.CursorID = pos.ID
	}

	events, total, err := s.store.ListEvents(reqCtx, filter)
	if err != nil {
		return nil, err
	}
	hasMore := len(events) > filter.Limit
	if hasMore {
		events = events[:filter.Limit]
	}
	var nextCursor *string
	if hasMore && len(events) > 0 && filter.SortBy == "time" && filter.SortDir == "desc" {
		last := events[len(events)-1]
		if encoded, eErr := pagination.EncodeCursor(secret, "events", filterHash, last.CreatedAt, last.ID); eErr == nil {
			nextCursor = &encoded
		}
	}

	return generated.ListEvents200JSONResponse{
		Events:     toAuditEventDTOs(events),
		Total:      total,
		NextCursor: nextCursor,
		HasMore:    boolPtr(hasMore),
	}, nil
}

func parseEventFilter(params generated.ListEventsParams) (store.EventFilter, string, string) {
	filter := store.EventFilter{Limit: 50, FetchExtra: true}
	if params.Repo != nil {
		filter.RepoFullName = strings.TrimSpace(*params.Repo)
	}
	if params.Pr != nil {
		filter.PRNumber = *params.Pr
	}
	if params.Kind != nil {
		filter.Kind = strings.TrimSpace(*params.Kind)
	}
	if params.Since != nil {
		since := params.Since.UTC()
		filter.Since = &since
	}
	if params.Until != nil {
		until := params.Until.UTC()
		filter.Until = &until
	}
	if params.Limit != nil {
		filter.Limit = *params.Limit
	}
	if filter.Limit <= 0 || filter.Limit > 200 {
		filter.Limit = 50
	}
	if params.Offset != nil {
		filter.Offset = *params.Offset
	}
	if filter.Offset < 0 {
		filter.Offset = 0
	}
	rawSortBy, rawSortDir := "", ""
	if params.SortBy != nil {
		rawSortBy = string(*params.SortBy)
	}
	if params.SortDir != nil {
		rawSortDir = string(*params.SortDir)
	}
	if _, ok := domain.NormalizeSortDir(rawSortDir); !ok {
		return store.EventFilter{}, "sort_dir", "invalid sort_dir (expected asc or desc)"
	}
	by, dir, ok := domain.NormalizeEventSort(rawSortBy, rawSortDir)
	if !ok {
		return store.EventFilter{}, "sort_by", "invalid sort_by (expected time, repo, kind, or actor)"
	}
	filter.SortBy = by
	filter.SortDir = dir
	return filter, "", ""
}

func hashEventFilter(filter store.EventFilter) string {
	return pagination.HashFilters(struct {
		Repo         string   `json:"r"`
		AllowedRepos []string `json:"ar,omitempty"`
		PR           int      `json:"p"`
		Kind         string   `json:"k"`
		Since        string   `json:"s"`
		Until        string   `json:"u"`
		SortBy       string   `json:"sb,omitempty"`
		SortDir      string   `json:"sd,omitempty"`
	}{
		Repo:         strings.ToLower(filter.RepoFullName),
		AllowedRepos: filter.AllowedRepos,
		PR:           filter.PRNumber,
		Kind:         filter.Kind,
		Since:        formatOptionalFilterTime(filter.Since),
		Until:        formatOptionalFilterTime(filter.Until),
		SortBy:       filter.SortBy,
		SortDir:      filter.SortDir,
	})
}

func toAuditEventDTOs(events []domain.AuditEvent) []generated.AuditEvent {
	out := make([]generated.AuditEvent, 0, len(events))
	for _, ev := range events {
		out = append(out, generated.AuditEvent{
			ID:            ev.ID,
			RepoFullName:  ev.RepoFullName,
			PrNumber:      ev.PRNumber,
			Kind:          ev.Kind,
			FromState:     strPtrOrNil(ev.FromState),
			ToState:       strPtrOrNil(ev.ToState),
			HeadSha:       strPtrOrNil(ev.HeadSHA),
			Actor:         strPtrOrNil(ev.Actor),
			Message:       ev.Message,
			MessageKey:    strPtrOrNil(ev.MessageKey),
			MessageParams: localizedParamsPtr(ev.MessageParams),
			DetailsJSON:   strPtrOrNil(ev.DetailsJSON),
			CreatedAt:     ev.CreatedAt,
		})
	}
	return out
}

func formatOptionalFilterTime(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return pagination.FormatCursorTime(*t)
}
