package domain

import (
	"fmt"
	"path"
	"strings"
	"time"
)

// ForgeInstallation records external Forge App installation metadata persisted in SQLite.
type ForgeInstallation struct {
	Provider       string    `json:"provider"`
	InstallationID int64     `json:"installation_id"`
	AppID          int64     `json:"app_id"`
	AccountLogin   string    `json:"account_login,omitempty"`
	TokenExpiresAt time.Time `json:"token_expires_at,omitempty"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// PRStack represents an auto-discovered chain of stacked pull requests where each child PR
// targets its parent PR's head branch (root -> child1 -> ... -> tip).
type PRStack struct {
	ID             string    `json:"id"`
	RepoFullName   string    `json:"repo_full_name"`
	RootBaseBranch string    `json:"root_base_branch"`
	TipPRNumber    int       `json:"tip_pr_number"`
	MemberPRs      []int     `json:"member_prs"`
	State          string    `json:"state"` // ACTIVE, MERGED, DISSOLVED
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// CrossRepoDependency represents a "Depends-On: owner/repo#123" edge between pull requests
// in different repositories.
type CrossRepoDependency struct {
	RepoFullName       string    `json:"repo_full_name"`
	PRNumber           int       `json:"pr_number"`
	TargetRepoFullName string    `json:"target_repo_full_name"`
	TargetPRNumber     int       `json:"target_pr_number"`
	CreatedAt          time.Time `json:"created_at,omitempty"`
}

// CIRunTelemetry records a single CI job or test execution outcome for denominator-accurate
// flaky rate computation.
type CIRunTelemetry struct {
	ID           int64     `json:"id"`
	RepoFullName string    `json:"repo_full_name"`
	JobName      string    `json:"job_name"`
	TestName     string    `json:"test_name,omitempty"`
	HeadSHA      string    `json:"head_sha,omitempty"`
	RunID        int64     `json:"run_id,omitempty"`
	Outcome      string    `json:"outcome"` // passed, failed, retried, quarantined
	ObservedAt   time.Time `json:"observed_at"`
}

// QuarantinedCheck temporarily exempts a flaky required check/job from blocking merges until ExpiresAt.
type QuarantinedCheck struct {
	Name      string     `json:"name" yaml:"name" toml:"name"`
	Reason    string     `json:"reason,omitempty" yaml:"reason,omitempty" toml:"reason,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty" yaml:"expires_at,omitempty" toml:"expires_at,omitempty"`
}

// IsActive reports whether the quarantine entry is currently in effect at now.
func (q QuarantinedCheck) IsActive(now time.Time) bool {
	if strings.TrimSpace(q.Name) == "" {
		return false
	}
	if q.ExpiresAt != nil && !q.ExpiresAt.IsZero() && !now.Before(*q.ExpiresAt) {
		return false
	}
	return true
}

// Matches reports whether checkName matches this quarantine entry (exact case-insensitive or glob).
func (q QuarantinedCheck) Matches(checkName string, now time.Time) bool {
	if !q.IsActive(now) {
		return false
	}
	pat := strings.ToLower(strings.TrimSpace(q.Name))
	val := strings.ToLower(strings.TrimSpace(checkName))
	if pat == "" || val == "" {
		return false
	}
	if pat == val {
		return true
	}
	if !strings.ContainsRune(pat, '\x00') && !strings.ContainsRune(val, '\x00') {
		ok, err := path.Match(strings.ReplaceAll(pat, "/", "\x00"), strings.ReplaceAll(val, "/", "\x00"))
		return err == nil && ok
	}
	ok, err := path.Match(pat, val)
	return err == nil && ok
}

// IsCheckQuarantined reports whether checkName is covered by an active (non-expired) quarantine rule.
func (p GlobalPolicy) IsCheckQuarantined(checkName string, now time.Time) bool {
	for _, q := range p.QuarantinedChecks {
		if q.Matches(checkName, now) {
			return true
		}
	}
	return false
}

// ValidateQuarantinedChecks validates quarantine entries on global policy or repo overrides.
func ValidateQuarantinedChecks(checks []QuarantinedCheck) error {
	if len(checks) > 50 {
		return fmt.Errorf("%w: quarantined_checks cannot exceed 50 entries", ErrInvalidPolicy)
	}
	for i, q := range checks {
		if strings.TrimSpace(q.Name) == "" {
			return fmt.Errorf("%w: quarantined_checks[%d].name is required", ErrInvalidPolicy, i)
		}
		if len(q.Name) > 200 {
			return fmt.Errorf("%w: quarantined_checks[%d].name exceeds 200 characters", ErrInvalidPolicy, i)
		}
		if len(q.Reason) > 300 {
			return fmt.Errorf("%w: quarantined_checks[%d].reason exceeds 300 characters", ErrInvalidPolicy, i)
		}
	}
	return nil
}

// CloneQuarantinedChecks returns a deep copy of quarantined checks.
func CloneQuarantinedChecks(in []QuarantinedCheck) []QuarantinedCheck {
	if len(in) == 0 {
		return nil
	}
	out := make([]QuarantinedCheck, len(in))
	for i, q := range in {
		cp := q
		if q.ExpiresAt != nil {
			t := q.ExpiresAt.UTC()
			cp.ExpiresAt = &t
		}
		out[i] = cp
	}
	return out
}
