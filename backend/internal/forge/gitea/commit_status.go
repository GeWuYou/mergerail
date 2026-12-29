package gitea

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/GeWuYou/mergerail/internal/forge"
)

var _ forge.StatusReporter = (*Client)(nil)

const maxGiteaStatusDescriptionRunes = 255

type createCommitStatusPayload struct {
	State       string `json:"state"`
	Context     string `json:"context"`
	Description string `json:"description"`
	TargetURL   string `json:"target_url,omitempty"`
}

// ReportCommitStatus publishes a commit status on owner/repo at sha via Gitea REST v1.
func (c *Client) ReportCommitStatus(ctx context.Context, owner, repo, sha, state, contextName, description, targetURL string) error {
	cleanOwner := strings.TrimSpace(owner)
	cleanRepo := strings.TrimSpace(repo)
	cleanSHA := strings.TrimSpace(sha)
	cleanCtx := strings.TrimSpace(contextName)
	if cleanOwner == "" || cleanRepo == "" {
		return errors.New("gitea commit status: owner and repo are required")
	}
	if cleanSHA == "" {
		return errors.New("gitea commit status: sha is required")
	}
	if cleanCtx == "" {
		return errors.New("gitea commit status: context is required")
	}
	normState, err := normalizeReportStatusState(state)
	if err != nil {
		return err
	}
	payload := createCommitStatusPayload{
		State:       normState,
		Context:     cleanCtx,
		Description: truncateStatusDescription(description, maxGiteaStatusDescriptionRunes),
		TargetURL:   strings.TrimSpace(targetURL),
	}
	p := fmt.Sprintf("/repos/%s/%s/statuses/%s",
		url.PathEscape(cleanOwner), url.PathEscape(cleanRepo), url.PathEscape(cleanSHA))
	_, _, err = c.doRaw(ctx, http.MethodPost, p, payload, nil)
	return err
}

func normalizeReportStatusState(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "pending":
		return "pending", nil
	case "success":
		return "success", nil
	case "failure", "failed":
		return "failure", nil
	case "error":
		return "error", nil
	default:
		return "", fmt.Errorf("gitea commit status: invalid state %q", raw)
	}
}

func truncateStatusDescription(raw string, maxRunes int) string {
	s := strings.TrimSpace(raw)
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	if maxRunes <= 3 {
		return string(runes[:maxRunes])
	}
	return strings.TrimSpace(string(runes[:maxRunes-3])) + "..."
}
