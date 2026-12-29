// Package domain defines core MergeRail models, policies, naming templates, and domain errors.
package domain

import "time"

// FailedJobSummary captures concise diagnostic metadata and a sanitized log tail for a failed CI job.
type FailedJobSummary struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
	URL        string `json:"url,omitempty"`
	LogTail    string `json:"log_tail,omitempty"`
}

// CheckRunSummary captures one normalized CI job or commit status observed for a candidate commit.
type CheckRunSummary struct {
	Name        string    `json:"name"`
	Status      string    `json:"status"`
	Conclusion  string    `json:"conclusion,omitempty"`
	URL         string    `json:"url,omitempty"`
	StartedAt   time.Time `json:"started_at,omitempty"`
	CompletedAt time.Time `json:"completed_at,omitempty"`
	RunnerName  string    `json:"runner_name,omitempty"`
	Quarantined bool      `json:"quarantined,omitempty"`
}

// CIObservation is scheduler evidence for a particular head and target base.
type CIObservation struct {
	Reason           string             `json:"reason"`
	HeadSHA          string             `json:"head_sha"`
	BaseSHA          string             `json:"base_sha"`
	Summary          string             `json:"summary,omitempty"`
	SummaryKey       string             `json:"summary_key,omitempty"`
	SummaryParams    map[string]string  `json:"summary_params,omitempty"`
	URL              string             `json:"url,omitempty"`
	FailedJobs       []FailedJobSummary `json:"failed_jobs,omitempty"`
	CheckRuns        []CheckRunSummary  `json:"check_runs,omitempty"`
	WaitingForRunner bool               `json:"waiting_for_runner,omitempty"`
	QueueWaitSec     int                `json:"queue_wait_sec,omitempty"`
	Since            time.Time          `json:"since"`
	ObservedAt       time.Time          `json:"observed_at"`
}
