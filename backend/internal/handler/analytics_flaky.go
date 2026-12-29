package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/metrics"
)

// GetFlakyJobs returns the aggregated flaky CI job leaderboard with suggested retry glob patterns.
func (s *Server) GetFlakyJobs(ctx context.Context, request generated.GetFlakyJobsRequestObject) (generated.GetFlakyJobsResponseObject, error) {
	ctx = requestContext(ctx)
	actor, err := s.authorize(ctx, auth.CapDashboardRead)
	if err != nil {
		return nil, err
	}
	window := "7d"
	if request.Params.Window != nil && strings.TrimSpace(string(*request.Params.Window)) != "" {
		window = strings.TrimSpace(string(*request.Params.Window))
	}
	repoFilter := ""
	if request.Params.Repo != nil {
		repoFilter = strings.TrimSpace(*request.Params.Repo)
	}
	if repoFilter != "" && !actor.AllowsRepo(repoFilter) {
		return nil, domain.ErrForbidden
	}
	limit := 20
	if request.Params.Limit != nil {
		limit = *request.Params.Limit
	}
	resp, err := s.computeFlakyJobs(ctx, window, repoFilter, limit, actor.AllowedRepos)
	if err != nil {
		return nil, err
	}
	return generated.GetFlakyJobs200JSONResponse(resp), nil
}

type flakyJobKey struct {
	repo string
	job  string
}

type flakyJobAgg struct {
	repo        string
	jobName     string
	retryCount  int
	failedCount int
	totalRuns   int
	flakyTests  map[string]struct{}
	lastSeenAt  time.Time
}

func (s *Server) computeFlakyJobs(ctx context.Context, window, repoFilter string, limit int, allowedRepos []string) (generated.FlakyJobsResponse, error) {
	now := time.Now().UTC()
	window, since := resolveAnalyticsWindow(window, now)
	limit = clampFlakyLimit(limit)

	events, err := s.store.ListAnalyticsEventsScoped(ctx, since, repoFilter, allowedRepos)
	if err != nil {
		return generated.FlakyJobsResponse{}, err
	}
	completed, err := s.store.ListCompletedItemsSinceScoped(ctx, since, repoFilter, allowedRepos)
	if err != nil {
		return generated.FlakyJobsResponse{}, err
	}
	openItems, err := s.store.ListOpenQueueItemsScoped(ctx, allowedRepos)
	if err != nil {
		return generated.FlakyJobsResponse{}, err
	}
	telemetry, err := s.store.ListCIRunTelemetrySinceScoped(ctx, since, repoFilter, allowedRepos)
	if err != nil {
		telemetry = nil
	}

	agg := make(map[flakyJobKey]*flakyJobAgg)
	accumulateFlakyEvents(agg, events)
	accumulateFlakyItemFailures(agg, completed, repoFilter, now)
	accumulateFlakyItemFailures(agg, openItems, repoFilter, now)
	accumulateCIRunTelemetry(agg, telemetry)

	return generated.FlakyJobsResponse{
		Window:      window,
		Repo:        strPtrOrNil(repoFilter),
		GeneratedAt: now,
		Jobs:        s.finalizeFlakyJobs(agg, limit, now),
	}, nil
}

func clampFlakyLimit(limit int) int {
	if limit <= 0 {
		return 20
	}
	if limit > 100 {
		return 100
	}
	return limit
}

func touchFlakyJob(agg map[flakyJobKey]*flakyJobAgg, repo, jobName string, seenAt time.Time) *flakyJobAgg {
	repo = strings.TrimSpace(repo)
	jobName = strings.TrimSpace(jobName)
	if repo == "" || jobName == "" {
		return nil
	}
	key := flakyJobKey{repo: strings.ToLower(repo), job: strings.ToLower(jobName)}
	entry, ok := agg[key]
	if !ok {
		entry = &flakyJobAgg{repo: repo, jobName: jobName, lastSeenAt: seenAt}
		agg[key] = entry
		return entry
	}
	if seenAt.After(entry.lastSeenAt) {
		entry.lastSeenAt = seenAt
	}
	return entry
}

func accumulateFlakyEvents(agg map[flakyJobKey]*flakyJobAgg, events []domain.AuditEvent) {
	for _, ev := range events {
		if ev.Kind != string(domain.QueueEventCIFlakyRetried) {
			continue
		}
		for _, name := range extractFlakyEventJobNames(ev) {
			if ent := touchFlakyJob(agg, ev.RepoFullName, name, ev.CreatedAt); ent != nil {
				ent.retryCount++
			}
		}
	}
}

func accumulateFlakyItemFailures(agg map[flakyJobKey]*flakyJobAgg, items []domain.QueueItem, repoFilter string, fallbackNow time.Time) {
	for _, it := range items {
		if repoFilter != "" && !strings.EqualFold(repoFilter, it.RepoFullName) {
			continue
		}
		obsAt := resolveObservationTime(it, fallbackNow)
		for _, fj := range it.CIObservation.FailedJobs {
			if ent := touchFlakyJob(agg, it.RepoFullName, fj.Name, obsAt); ent != nil {
				ent.failedCount++
			}
		}
	}
}

func resolveObservationTime(it domain.QueueItem, fallbackNow time.Time) time.Time {
	if !it.CIObservation.ObservedAt.IsZero() {
		return it.CIObservation.ObservedAt
	}
	if !it.UpdatedAt.IsZero() {
		return it.UpdatedAt
	}
	return fallbackNow
}

func accumulateCIRunTelemetry(agg map[flakyJobKey]*flakyJobAgg, rows []domain.CIRunTelemetry) {
	// Deduplicate denominator runs per (repo, job, run_id, head_sha, outcome) when multiple test rows exist for one job run.
	type runKey struct {
		repo, job, sha, outcome string
		runID                   int64
	}
	countedRuns := make(map[runKey]bool, len(rows))
	for _, row := range rows {
		ent := touchFlakyJob(agg, row.RepoFullName, row.JobName, row.ObservedAt)
		if ent == nil {
			continue
		}
		if tn := strings.TrimSpace(row.TestName); tn != "" && (row.Outcome == "failed" || row.Outcome == "retried") {
			if ent.flakyTests == nil {
				ent.flakyTests = make(map[string]struct{})
			}
			ent.flakyTests[tn] = struct{}{}
		}
		rk := runKey{
			repo:    strings.ToLower(strings.TrimSpace(row.RepoFullName)),
			job:     strings.ToLower(strings.TrimSpace(row.JobName)),
			sha:     strings.ToLower(strings.TrimSpace(row.HeadSHA)),
			outcome: strings.ToLower(strings.TrimSpace(row.Outcome)),
			runID:   row.RunID,
		}
		if rk.runID > 0 || rk.sha != "" {
			if countedRuns[rk] {
				continue
			}
			countedRuns[rk] = true
		}
		ent.totalRuns++
	}
}

func (s *Server) finalizeFlakyJobs(agg map[flakyJobKey]*flakyJobAgg, limit int, now time.Time) []generated.FlakyJobStat {
	jobs := make([]generated.FlakyJobStat, 0, len(agg))
	for _, ent := range agg {
		if ent.retryCount == 0 && ent.failedCount == 0 && len(ent.flakyTests) == 0 {
			continue
		}
		jobs = append(jobs, s.buildFlakyJobStat(ent, now))
	}
	sort.Slice(jobs, func(i, j int) bool {
		return flakyJobLess(jobs[i], jobs[j])
	})
	if len(jobs) > limit {
		return jobs[:limit]
	}
	return jobs
}

func (s *Server) buildFlakyJobStat(ent *flakyJobAgg, now time.Time) generated.FlakyJobStat {
	seenAt := ent.lastSeenAt
	if seenAt.IsZero() {
		seenAt = now
	}
	stat := generated.FlakyJobStat{
		JobName:       ent.jobName,
		RepoFullName:  ent.repo,
		RetryCount:    ent.retryCount,
		FailedCount:   ent.failedCount,
		SuggestedGlob: suggestFlakyJobGlob(ent.jobName),
		LastSeenAt:    seenAt,
	}
	denom := max(ent.totalRuns, ent.retryCount+ent.failedCount)
	if denom > 0 {
		tr := denom
		stat.TotalRuns = &tr
		flakyNumer := ent.retryCount
		if flakyNumer == 0 {
			flakyNumer = ent.failedCount
		}
		rate := min(float32(float64(flakyNumer)*100.0/float64(denom)), float32(100))
		stat.FlakeRatePct = &rate
	}
	if len(ent.flakyTests) > 0 {
		tests := make([]string, 0, len(ent.flakyTests))
		for tn := range ent.flakyTests {
			tests = append(tests, tn)
		}
		sort.Strings(tests)
		stat.FlakyTests = &tests
	}
	if s.isFlakyJobQuarantined(ent.repo, ent.jobName, now) {
		q := true
		stat.Quarantined = &q
	}
	return stat
}

func (s *Server) isFlakyJobQuarantined(repoFullName, jobName string, now time.Time) bool {
	if s == nil || s.policy == nil {
		return false
	}
	owner, repo, ok := forge.SplitRepoPath(repoFullName)
	if !ok {
		return false
	}
	return s.policy.EffectiveLocal(owner, repo, "").IsCheckQuarantined(jobName, now)
}

func flakyJobLess(a, b generated.FlakyJobStat) bool {
	if totalA, totalB := a.RetryCount+a.FailedCount, b.RetryCount+b.FailedCount; totalA != totalB {
		return totalA > totalB
	}
	if a.RetryCount != b.RetryCount {
		return a.RetryCount > b.RetryCount
	}
	if a.FailedCount != b.FailedCount {
		return a.FailedCount > b.FailedCount
	}
	if !a.LastSeenAt.Equal(b.LastSeenAt) {
		return a.LastSeenAt.After(b.LastSeenAt)
	}
	if a.RepoFullName != b.RepoFullName {
		return a.RepoFullName < b.RepoFullName
	}
	return a.JobName < b.JobName
}

func extractFlakyEventJobNames(ev domain.AuditEvent) []string {
	if raw := strings.TrimSpace(ev.MessageParams["jobs"]); raw != "" {
		return splitNonEmptyCSV(raw)
	}
	if names := extractFlakyDetailsJobs(ev.DetailsJSON); len(names) > 0 {
		return names
	}
	if _, after, ok := strings.Cut(ev.Message, "): "); ok {
		return splitNonEmptyCSV(after)
	}
	return nil
}

func extractFlakyDetailsJobs(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var meta struct {
		Jobs    []string `json:"jobs"`
		JobName string   `json:"job_name"`
	}
	if err := json.Unmarshal([]byte(raw), &meta); err != nil {
		return nil
	}
	if len(meta.Jobs) > 0 {
		return meta.Jobs
	}
	if name := strings.TrimSpace(meta.JobName); name != "" {
		return []string{name}
	}
	return nil
}

func splitNonEmptyCSV(raw string) []string {
	out := make([]string, 0, 4)
	var cur strings.Builder
	depth := 0
	for _, r := range raw {
		switch r {
		case '(':
			depth++
			cur.WriteRune(r)
		case ')':
			if depth > 0 {
				depth--
			}
			cur.WriteRune(r)
		case ',':
			if depth == 0 {
				if trimmed := strings.TrimSpace(cur.String()); trimmed != "" {
					out = append(out, trimmed)
				}
				cur.Reset()
			} else {
				cur.WriteRune(r)
			}
		default:
			cur.WriteRune(r)
		}
	}
	if trimmed := strings.TrimSpace(cur.String()); trimmed != "" {
		out = append(out, trimmed)
	}
	return out
}

var matrixParenSuffixRe = regexp.MustCompile(`\s*\([^)]*\)\s*$`)

func suggestFlakyJobGlob(jobName string) string {
	clean := strings.TrimSpace(jobName)
	if clean == "" {
		return "*"
	}
	if matrixParenSuffixRe.MatchString(clean) {
		prefix := strings.TrimSpace(matrixParenSuffixRe.ReplaceAllString(clean, ""))
		if prefix != "" {
			return prefix + " (*)"
		}
	}
	return clean
}

func computeOldestQueuedAgePtr(openItems []domain.QueueItem, repoFilter string, now time.Time) *int {
	filtered := make([]domain.QueueItem, 0, len(openItems))
	hasQueued := false
	for _, it := range openItems {
		if repoFilter != "" && !strings.EqualFold(repoFilter, it.RepoFullName) {
			continue
		}
		if (it.State == domain.StateQueued || it.State == domain.StateWaitingDep) && !it.EnqueuedAt.IsZero() {
			hasQueued = true
		}
		filtered = append(filtered, it)
	}
	if !hasQueued {
		return nil
	}
	age := metrics.OldestQueuedAgeSeconds(filtered, now)
	return &age
}

func computeRepoHealthScore(agg *repoAgg, successRate *float32, avgLeadSec *int) *generated.RepoHealthScore {
	score := 100
	factors := make([]generated.RepoHealthFactor, 0, 5)
	deduct := func(code string, delta int, summary string) {
		score += delta
		factors = append(factors, generated.RepoHealthFactor{
			Code:    code,
			Delta:   delta,
			Summary: summary,
		})
	}

	if agg.paused {
		deduct("repo_paused", -25, "Repository merge queue is currently paused")
	}
	if agg.dryRun {
		deduct("dry_run_active", -10, "Repository is running in dry-run mode")
	}
	if successRate != nil && (agg.mergedByQueue+agg.ejected) >= 2 {
		rate := float64(*successRate)
		switch {
		case rate < 50:
			deduct("low_merge_success_rate", -35, fmt.Sprintf("Merge success rate is critically low (%.1f%%)", rate))
		case rate < 70:
			deduct("low_merge_success_rate", -25, fmt.Sprintf("Merge success rate is low (%.1f%%)", rate))
		case rate < 85:
			deduct("low_merge_success_rate", -15, fmt.Sprintf("Merge success rate is below target (%.1f%%)", rate))
		case rate < 95:
			deduct("low_merge_success_rate", -5, fmt.Sprintf("Minor ejection overhead (%.1f%% merge success)", rate))
		}
	}
	if agg.queuedCount >= 10 {
		deduct("high_queue_backlog", -20, fmt.Sprintf("%d PRs waiting in queue backlog", agg.queuedCount))
	} else if agg.queuedCount >= 5 {
		deduct("elevated_queue_backlog", -10, fmt.Sprintf("%d PRs waiting in queue backlog", agg.queuedCount))
	}
	if avgLeadSec != nil {
		if *avgLeadSec > 3600 {
			deduct("high_lead_time", -15, fmt.Sprintf("Average merge lead time exceeds 60m (%dm)", *avgLeadSec/60))
		} else if *avgLeadSec > 1800 {
			deduct("elevated_lead_time", -8, fmt.Sprintf("Average merge lead time exceeds 30m (%dm)", *avgLeadSec/60))
		}
	}
	if agg.mergedExternally > 0 && agg.mergedExternally > agg.mergedByQueue {
		deduct("external_merge_bypass", -10, fmt.Sprintf("%d PRs merged externally vs %d via queue", agg.mergedExternally, agg.mergedByQueue))
	}

	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}
	grade := generated.F
	switch {
	case score >= 90:
		grade = generated.A
	case score >= 80:
		grade = generated.B
	case score >= 70:
		grade = generated.C
	case score >= 60:
		grade = generated.D
	}
	return &generated.RepoHealthScore{
		Score:   score,
		Grade:   grade,
		Factors: factors,
	}
}
