package chatops

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// SignSlackRequest computes Slack's v0 HMAC-SHA256 signature for (timestamp, rawBody, signingSecret).
func SignSlackRequest(timestamp string, rawBody []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("v0:" + strings.TrimSpace(timestamp) + ":"))
	_, _ = mac.Write(rawBody)
	return "v0=" + hex.EncodeToString(mac.Sum(nil))
}

type slackInteractionPayload struct {
	Type string `json:"type"`
	User struct {
		ID       string `json:"id"`
		Username string `json:"username"`
		Name     string `json:"name"`
	} `json:"user"`
	Actions []struct {
		ActionID string `json:"action_id"`
		Value    string `json:"value"`
	} `json:"actions"`
}

type actionValuePayload struct {
	Action   string `json:"action,omitempty"`
	Repo     string `json:"repo"`
	PRNumber int    `json:"pr_number"`
}

// VerifyAndParseSlack verifies Slack's X-Slack-Request-Timestamp + X-Slack-Signature HMAC-SHA256
// headers with replay protection, then parses the interactive action payload.
func (s *Service) VerifyAndParseSlack(headers http.Header, rawBody []byte) (ActionRequest, error) {
	secret := strings.TrimSpace(s.cfg.SlackSigningSecret)
	if secret == "" {
		return ActionRequest{}, ErrNotConfigured
	}
	tsStr := strings.TrimSpace(headers.Get("X-Slack-Request-Timestamp"))
	sig := strings.TrimSpace(headers.Get("X-Slack-Signature"))
	if tsStr == "" || sig == "" {
		return ActionRequest{}, ErrInvalidSig
	}
	tsSec, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		return ActionRequest{}, ErrInvalidSig
	}
	expected := SignSlackRequest(tsStr, rawBody, secret)
	if !hmac.Equal([]byte(expected), []byte(sig)) {
		return ActionRequest{}, ErrInvalidSig
	}
	if err := s.checkAndRecordReplay("slack:"+tsStr+":"+sig, time.Unix(tsSec, 0).UTC()); err != nil {
		return ActionRequest{}, err
	}

	jsonBytes := rawBody
	ct := strings.ToLower(headers.Get("Content-Type"))
	if strings.Contains(ct, "application/x-www-form-urlencoded") || strings.HasPrefix(string(rawBody), "payload=") {
		vals, err := url.ParseQuery(string(rawBody))
		if err != nil {
			return ActionRequest{}, fmt.Errorf("%w: invalid form payload", ErrInvalidAction)
		}
		p := strings.TrimSpace(vals.Get("payload"))
		if p == "" {
			return ActionRequest{}, fmt.Errorf("%w: missing slack payload field", ErrInvalidAction)
		}
		jsonBytes = []byte(p)
	}

	var parsed slackInteractionPayload
	if err := json.Unmarshal(jsonBytes, &parsed); err != nil {
		return ActionRequest{}, fmt.Errorf("%w: invalid slack json payload", ErrInvalidAction)
	}
	if len(parsed.Actions) == 0 {
		return ActionRequest{}, fmt.Errorf("%w: slack interaction has no actions", ErrInvalidAction)
	}
	act := parsed.Actions[0]
	var val actionValuePayload
	if err := json.Unmarshal([]byte(act.Value), &val); err != nil {
		return ActionRequest{}, fmt.Errorf("%w: invalid slack action value json", ErrInvalidAction)
	}
	actionName := strings.TrimSpace(act.ActionID)
	if val.Action != "" {
		actionName = strings.TrimSpace(val.Action)
	}
	userName := strings.TrimSpace(parsed.User.Username)
	if userName == "" {
		userName = strings.TrimSpace(parsed.User.Name)
	}
	return ActionRequest{
		Provider: "slack",
		UserID:   strings.TrimSpace(parsed.User.ID),
		UserName: userName,
		Action:   actionName,
		Repo:     val.Repo,
		PRNumber: val.PRNumber,
	}, nil
}
