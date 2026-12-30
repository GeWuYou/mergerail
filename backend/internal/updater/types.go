package updater

import (
	"errors"
	"time"
)

// Sentinel errors returned when an update cannot be verified or dispatched.
var (
	ErrExecutorDisabled              = errors.New("automatic update executor is not configured")
	ErrExecutorUnavailable           = errors.New("automatic update executor is unreachable or unavailable")
	ErrExecutorSelfUpdateUnsupported = errors.New("running updater sidecar does not support self-update; upgrade mergerail-updater to v0.30.0 or newer via Docker Compose first")
	ErrManifestUnverified            = errors.New("target release does not have a verified release manifest")
	ErrUpdaterManifestUnverified     = errors.New("target release does not have a verified updater image manifest")
	ErrInvalidTarget                 = errors.New("requested target version does not match a verified upstream release")
	ErrInvalidStrategy               = errors.New("unsupported update strategy (expected blue_green or recreate)")
	ErrQueueBusy                     = errors.New("merge queue currently has active head PRs; wait for idle or pass force_when_busy=true")
	ErrUpdateInProgress              = errors.New("another update operation is already in progress")
)

// Supported update cutover strategies.
const (
	StrategyBlueGreen = "blue_green"
	StrategyRecreate  = "recreate"
)

// BuildInfo carries compile-time identity injected via -ldflags.
type BuildInfo struct {
	Version   string
	GitCommit string
	BuildTime string
}

// OperationState mirrors OpenAPI UpdateOperationState.
type OperationState string

// Lifecycle states for an update operation persisted in status.json.
const (
	StateIdle         OperationState = "idle"
	StateBackingUp    OperationState = "backing_up"
	StatePulling      OperationState = "pulling"
	StateStagingGreen OperationState = "staging_green"
	StateRecreating   OperationState = "recreating"
	StateVerifying    OperationState = "verifying"
	StateSucceeded    OperationState = "succeeded"
	StateRolledBack   OperationState = "rolled_back"
	StateFailed       OperationState = "failed"
)

// IsInProgress reports whether an update operation is actively running.
func (s OperationState) IsInProgress() bool {
	switch s {
	case StateBackingUp, StatePulling, StateStagingGreen, StateRecreating, StateVerifying:
		return true
	default:
		return false
	}
}

// CleanupSummary records post-update container and image cleanup results.
type CleanupSummary struct {
	Skipped           bool     `json:"skipped"`
	RemovedContainers int      `json:"removed_containers"`
	RemovedImages     int      `json:"removed_images"`
	Warnings          []string `json:"warnings,omitempty"`
}

// OperationStatus is persisted atomically in <stateDir>/status.json shared between server and updater sidecar.
type OperationStatus struct {
	OperationID    string          `json:"operation_id"`
	State          OperationState  `json:"state"`
	Progress       int             `json:"progress"`
	FromVersion    string          `json:"from_version"`
	TargetVersion  string          `json:"target_version"`
	Message        string          `json:"message"`
	Strategy       string          `json:"strategy,omitempty"`
	FailedStage    string          `json:"failed_stage,omitempty"`
	BackupPath     string          `json:"backup_path,omitempty"`
	StartedAt      *time.Time      `json:"started_at,omitempty"`
	UpdatedAt      time.Time       `json:"updated_at"`
	Error          string          `json:"error,omitempty"`
	CleanupSummary *CleanupSummary `json:"cleanup_summary,omitempty"`
}

// ReleaseManifest is the machine-readable release authority attached to GitHub Releases.
type ReleaseManifest struct {
	SchemaVersion   int    `json:"schema_version"`
	Version         string `json:"version"`
	ReleaseTag      string `json:"release_tag"`
	Channel         string `json:"channel"`
	PublishedAt     string `json:"published_at,omitempty"`
	ReleaseNotesURL string `json:"release_notes_url,omitempty"`
	Images          struct {
		Server  ManifestImage `json:"server"`
		Updater ManifestImage `json:"updater,omitempty"`
	} `json:"images"`
	ChecksumsAsset string `json:"checksums_asset,omitempty"`
}

// ManifestImage identifies an immutable container image digest.
type ManifestImage struct {
	Image     string `json:"image"`
	Tag       string `json:"tag"`
	Digest    string `json:"digest"`
	Reference string `json:"reference"`
}

// Info aggregates current build metadata, upstream release discovery, and operation state.
type Info struct {
	CurrentVersion              string
	GitCommit                   string
	BuildTime                   string
	Channel                     string
	CheckEnabled                bool
	CleanupOldArtifacts         bool
	UpdateAvailable             bool
	LatestVersion               string
	LatestTag                   string
	PublishedAt                 *time.Time
	ReleaseURL                  string
	ReleaseNotes                string
	ImageRef                    string
	ImageDigest                 string
	ManifestVerified            bool
	UpdaterImageRef             string
	UpdaterImageDigest          string
	UpdaterManifestVerified     bool
	ExecutorMode                string
	ExecutorVersion             string
	ExecutorUpdateRecommended   bool
	ExecutorSelfUpdateSupported bool
	ExecutorError               string
	CanApply                    bool
	ActiveHeads                 int
	LastCheckedAt               *time.Time
	CheckError                  string
	Operation                   OperationStatus
}

// ApplyRequest captures caller parameters for triggering an update.
type ApplyRequest struct {
	TargetVersion       string
	ForceWhenBusy       bool
	CleanupOldArtifacts *bool
	Strategy            string
}

// ApplyUpdaterRequest captures caller parameters for triggering an updater sidecar self-update.
type ApplyUpdaterRequest struct {
	TargetVersion       string
	CleanupOldArtifacts *bool
}

// ApplyPayload is the HMAC-signed contract posted to the updater sidecar or external webhook.
type ApplyPayload struct {
	OperationID         string `json:"operation_id"`
	FromVersion         string `json:"from_version"`
	TargetVersion       string `json:"target_version"`
	TargetTag           string `json:"target_tag"`
	ImageRef            string `json:"image_ref"`
	ImageDigest         string `json:"image_digest"`
	BackupPath          string `json:"backup_path,omitempty"`
	CleanupOldArtifacts *bool  `json:"cleanup_old_artifacts,omitempty"`
	Strategy            string `json:"strategy,omitempty"`
}
