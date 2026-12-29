package domain

import "time"

// InstanceLease records single-writer leader election and monotonic fencing token state.
type InstanceLease struct {
	LeaseKey     string    `json:"lease_key"`
	HolderID     string    `json:"holder_id"`
	FencingToken int64     `json:"fencing_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// OffsiteBackupObject describes one encrypted offsite backup artifact stored in S3/R2/WebDAV/local.
type OffsiteBackupObject struct {
	Key          string    `json:"key"`
	SizeBytes    int64     `json:"size_bytes"`
	LastModified time.Time `json:"last_modified"`
	ETag         string    `json:"etag,omitempty"`
}

// OffsiteBackupStatus summarizes offsite backup provider configuration and last scheduled run state.
type OffsiteBackupStatus struct {
	Enabled           bool       `json:"enabled"`
	Provider          string     `json:"provider,omitempty"`
	Bucket            string     `json:"bucket,omitempty"`
	Prefix            string     `json:"prefix,omitempty"`
	Schedule          string     `json:"schedule,omitempty"`
	RetentionCount    int        `json:"retention_count"`
	Encrypted         bool       `json:"encrypted"`
	KeyID             string     `json:"key_id,omitempty"`
	PreviousKeysCount int        `json:"previous_keys_count,omitempty"`
	LastRunAt         *time.Time `json:"last_run_at,omitempty"`
	LastSuccessAt     *time.Time `json:"last_success_at,omitempty"`
	LastError         string     `json:"last_error,omitempty"`
	LastUploadedKey   string     `json:"last_uploaded_key,omitempty"`
}

// ChatOpsStatus summarizes signed interactive Slack & Feishu ChatOps callback readiness.
type ChatOpsStatus struct {
	SlackEnabled      bool     `json:"slack_enabled"`
	FeishuEnabled     bool     `json:"feishu_enabled"`
	SlackCallbackURL  string   `json:"slack_callback_url"`
	FeishuCallbackURL string   `json:"feishu_callback_url"`
	ReplayWindowSec   int      `json:"replay_window_sec"`
	AllowedUsersCount int      `json:"allowed_users_count"`
	SupportedActions  []string `json:"supported_actions"`
}
