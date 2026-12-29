package railclient

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/api/generated"
)

// HoldPR places a PR on hold and removes it from active queue scheduling.
func (c *Client) HoldPR(ctx context.Context, owner, repo string, pr int) (generated.ActionResult, error) {
	var out generated.ActionResult
	p := fmt.Sprintf("/api/v1/queues/%s/%s/items/%d/hold", url.PathEscape(owner), url.PathEscape(repo), pr)
	err := c.doJSON(ctx, http.MethodPost, p, nil, &out)
	return out, err
}

// UnholdPR removes hold labels from a PR and resumes merge queue eligibility.
func (c *Client) UnholdPR(ctx context.Context, owner, repo string, pr int) (generated.ActionResult, error) {
	var out generated.ActionResult
	p := fmt.Sprintf("/api/v1/queues/%s/%s/items/%d/unhold", url.PathEscape(owner), url.PathEscape(repo), pr)
	err := c.doJSON(ctx, http.MethodPost, p, nil, &out)
	return out, err
}

// DequeuePR cleanly dequeues a PR without marking it failed.
func (c *Client) DequeuePR(ctx context.Context, owner, repo string, pr int, reason string) (generated.ActionResult, error) {
	var out generated.ActionResult
	var body any
	if strings.TrimSpace(reason) != "" {
		body = map[string]string{"reason": strings.TrimSpace(reason)}
	}
	p := fmt.Sprintf("/api/v1/queues/%s/%s/items/%d/dequeue", url.PathEscape(owner), url.PathEscape(repo), pr)
	err := c.doJSON(ctx, http.MethodPost, p, body, &out)
	return out, err
}

// ListRepoStacks fetches active auto-discovered PR stacks for owner/repo.
func (c *Client) ListRepoStacks(ctx context.Context, owner, repo string) (generated.PRStackListResponse, error) {
	var out generated.PRStackListResponse
	p := fmt.Sprintf("/api/v1/repos/%s/%s/stacks", url.PathEscape(owner), url.PathEscape(repo))
	err := c.doJSON(ctx, http.MethodGet, p, nil, &out)
	return out, err
}

// WaitBatchOptions configures bounded waiting for an active speculative batch to finish.
type WaitBatchOptions struct {
	BatchID      string
	Timeout      time.Duration
	PollInterval time.Duration
	OnProgress   func(progress int, message string)
}

// WaitBatchResult captures the terminal outcome (or timeout snapshot) of waiting on a speculative batch.
type WaitBatchResult struct {
	RepoFullName  string                     `json:"repo_full_name"`
	BatchID       string                     `json:"batch_id"`
	State         string                     `json:"state"`
	Terminal      bool                       `json:"terminal"`
	TimedOut      bool                       `json:"timed_out"`
	ElapsedSec    int                        `json:"elapsed_sec"`
	Batch         *generated.ActiveBatchView `json:"batch,omitempty"`
	LastCISummary string                     `json:"last_ci_summary,omitempty"`
	LastError     string                     `json:"last_error,omitempty"`
}

// WaitBatch waits for an active batch on owner/repo to reach a terminal state using SSE + polling fallback.
func (c *Client) WaitBatch(ctx context.Context, owner, repo string, opts WaitBatchOptions) (WaitBatchResult, error) {
	subscribe := func(subCtx context.Context) (<-chan struct{}, func()) {
		streamCtx, cancel := context.WithCancel(subCtx)
		events := c.SubscribeStream(streamCtx, StreamOptions{})
		wakeups := make(chan struct{}, 1)
		go forwardQueueSSEWakeups(streamCtx, events, wakeups)
		return wakeups, cancel
	}
	return WaitBatchWithSignals(ctx, c, owner, repo, opts, subscribe)
}

func normalizeWaitBatchOpts(opts WaitBatchOptions) (time.Duration, time.Duration) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	if timeout > 30*time.Minute {
		timeout = 30 * time.Minute
	}
	pollInterval := opts.PollInterval
	if pollInterval <= 0 {
		pollInterval = 2 * time.Second
	}
	return timeout, pollInterval
}

func emitBatchProgress(onProgress func(progress int, message string), ticks int, res WaitBatchResult) {
	if onProgress == nil {
		return
	}
	msg := fmt.Sprintf("Batch %s state=%s", res.BatchID, res.State)
	if res.LastCISummary != "" {
		msg += " (" + res.LastCISummary + ")"
	}
	onProgress(ticks, msg)
}

// WaitBatchWithSignals waits for a repository batch using the supplied reader and wakeup signal source.
func WaitBatchWithSignals(
	ctx context.Context,
	reader PRStateReader,
	owner, repo string,
	opts WaitBatchOptions,
	subscribe func(context.Context) (<-chan struct{}, func()),
) (WaitBatchResult, error) {
	timeout, pollInterval := normalizeWaitBatchOpts(opts)
	started := time.Now()
	waitCtx, cancel := context.WithDeadline(ctx, started.Add(timeout))
	defer cancel()

	wakeups, unsub := subscribeWaitWakeups(waitCtx, subscribe)
	defer unsub()

	fullName := owner + "/" + repo
	targetBatchID := strings.TrimSpace(opts.BatchID)
	var lastBatch *generated.ActiveBatchView
	ticks := 0
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		ticks++
		res, done, err := inspectBatchOnce(waitCtx, reader, owner, repo, fullName, &targetBatchID, &lastBatch, started)
		if err != nil {
			return WaitBatchResult{}, err
		}
		emitBatchProgress(opts.OnProgress, ticks, res)
		if done {
			return res, nil
		}
		select {
		case <-waitCtx.Done():
			if ctx.Err() != nil {
				return WaitBatchResult{}, ctx.Err()
			}
			res.TimedOut = true
			res.ElapsedSec = int(time.Since(started).Seconds())
			return res, nil
		case _, ok := <-wakeups:
			if !ok {
				wakeups = nil
			}
		case <-ticker.C:
		}
	}
}

func matchActiveBatch(q generated.RepoQueueView, targetBatchID *string) *generated.ActiveBatchView {
	if q.ActiveBatches != nil {
		for i := range *q.ActiveBatches {
			b := (*q.ActiveBatches)[i]
			if *targetBatchID == "" || strings.EqualFold(b.ID, *targetBatchID) {
				cp := b
				if *targetBatchID == "" {
					*targetBatchID = b.ID
				}
				return &cp
			}
		}
	}
	if q.ActiveBatch != nil && (*targetBatchID == "" || strings.EqualFold(q.ActiveBatch.ID, *targetBatchID)) {
		cp := *q.ActiveBatch
		if *targetBatchID == "" {
			*targetBatchID = cp.ID
		}
		return &cp
	}
	return nil
}

func inspectBatchOnce(
	ctx context.Context,
	reader PRStateReader,
	owner, repo, fullName string,
	targetBatchID *string,
	lastBatch **generated.ActiveBatchView,
	started time.Time,
) (WaitBatchResult, bool, error) {
	q, err := reader.GetRepoQueue(ctx, owner, repo)
	if err != nil {
		return WaitBatchResult{}, false, err
	}
	if matched := matchActiveBatch(q, targetBatchID); matched != nil {
		*lastBatch = matched
		state := string(matched.State)
		terminal := state == "MERGED" || state == "FALLBACK" || state == "ABORTED"
		return WaitBatchResult{
			RepoFullName:  fullName,
			BatchID:       matched.ID,
			State:         state,
			Terminal:      terminal,
			ElapsedSec:    int(time.Since(started).Seconds()),
			Batch:         matched,
			LastCISummary: strPtrVal(matched.LastCiSummary),
		}, terminal, nil
	}
	if *lastBatch != nil {
		return WaitBatchResult{
			RepoFullName: fullName,
			BatchID:      (*lastBatch).ID,
			State:        "COMPLETED",
			Terminal:     true,
			ElapsedSec:   int(time.Since(started).Seconds()),
			Batch:        *lastBatch,
		}, true, nil
	}
	return WaitBatchResult{
		RepoFullName: fullName,
		BatchID:      *targetBatchID,
		State:        "NOT_ACTIVE",
		Terminal:     true,
		ElapsedSec:   int(time.Since(started).Seconds()),
	}, true, nil
}

func strPtrVal(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func formatWaitPRProgress(owner, repo string, pr int, obs prObservation) string {
	msg := fmt.Sprintf("%s/%s#%d state=%s", owner, repo, pr, obs.state)
	if obs.item != nil && obs.item.LastCISummary != "" {
		msg += " (" + obs.item.LastCISummary + ")"
	}
	return msg
}
