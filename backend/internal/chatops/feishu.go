package chatops

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// SignFeishuCallback computes Feishu/Lark's callback signature:
// hex(SHA-256(timestamp + nonce + signingSecret + rawBody)).
func SignFeishuCallback(timestamp, nonce, secret string, rawBody []byte) string {
	h := sha256.New()
	_, _ = h.Write([]byte(strings.TrimSpace(timestamp)))
	_, _ = h.Write([]byte(strings.TrimSpace(nonce)))
	_, _ = h.Write([]byte(secret))
	_, _ = h.Write(rawBody)
	return hex.EncodeToString(h.Sum(nil))
}

type feishuCallbackPayload struct {
	Type      string `json:"type"`
	Challenge string `json:"challenge"`
	Token     string `json:"token"`
	OpenID    string `json:"open_id"`
	UserID    string `json:"user_id"`
	Operator  struct {
		OpenID string `json:"open_id"`
		UserID string `json:"user_id"`
		Name   string `json:"name"`
	} `json:"operator"`
	Action struct {
		Value actionValuePayload `json:"value"`
	} `json:"action"`
	Event struct {
		Operator struct {
			OpenID string `json:"open_id"`
			UserID string `json:"user_id"`
			Name   string `json:"name"`
		} `json:"operator"`
		Action struct {
			Value actionValuePayload `json:"value"`
		} `json:"action"`
	} `json:"event"`
}

// FeishuParseOutcome represents either a verified URL challenge or a verified interactive action.
type FeishuParseOutcome struct {
	Challenge string
	Action    *ActionRequest
}

// VerifyAndParseFeishu verifies Feishu/Lark callback signature/token and replay headers,
// returning either a URL verification challenge or a parsed queue action.
func (s *Service) VerifyAndParseFeishu(headers http.Header, rawBody []byte) (FeishuParseOutcome, error) {
	secret := strings.TrimSpace(s.cfg.FeishuSigningSecret)
	verifyToken := strings.TrimSpace(s.cfg.FeishuVerificationToken)
	if secret == "" && verifyToken == "" {
		return FeishuParseOutcome{}, ErrNotConfigured
	}

	var parsed feishuCallbackPayload
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return FeishuParseOutcome{}, fmt.Errorf("%w: invalid feishu json payload", ErrInvalidAction)
	}

	if err := s.verifyFeishuAuth(headers, rawBody, parsed.Token, secret, verifyToken); err != nil {
		return FeishuParseOutcome{}, err
	}

	if strings.EqualFold(strings.TrimSpace(parsed.Type), "url_verification") && strings.TrimSpace(parsed.Challenge) != "" {
		return FeishuParseOutcome{Challenge: parsed.Challenge}, nil
	}

	val := parsed.Action.Value
	if val.Action == "" && val.Repo == "" {
		val = parsed.Event.Action.Value
	}
	userID := firstNonEmpty(parsed.Operator.OpenID, parsed.Event.Operator.OpenID, parsed.OpenID, parsed.Operator.UserID, parsed.Event.Operator.UserID, parsed.UserID)
	userName := firstNonEmpty(parsed.Operator.Name, parsed.Event.Operator.Name, userID)
	return FeishuParseOutcome{
		Action: &ActionRequest{
			Provider: "feishu",
			UserID:   userID,
			UserName: userName,
			Action:   val.Action,
			Repo:     val.Repo,
			PRNumber: val.PRNumber,
		},
	}, nil
}

func (s *Service) verifyFeishuAuth(headers http.Header, rawBody []byte, bodyToken, secret, verifyToken string) error {
	tsStr := strings.TrimSpace(headers.Get("X-Lark-Request-Timestamp"))
	nonce := strings.TrimSpace(headers.Get("X-Lark-Request-Nonce"))
	sig := strings.TrimSpace(headers.Get("X-Lark-Signature"))

	if secret != "" {
		if tsStr == "" || nonce == "" || sig == "" {
			return ErrInvalidSig
		}
		tsSec, err := strconv.ParseInt(tsStr, 10, 64)
		if err != nil {
			return ErrInvalidSig
		}
		expected := SignFeishuCallback(tsStr, nonce, secret, rawBody)
		if !hmac.Equal([]byte(strings.ToLower(expected)), []byte(strings.ToLower(sig))) {
			return ErrInvalidSig
		}
		if err := s.checkAndRecordReplay("feishu:"+tsStr+":"+nonce+":"+sig, time.Unix(tsSec, 0).UTC()); err != nil {
			return err
		}
		return nil
	}

	// Fallback to verification token + mandatory timestamp replay check when only verification token is set.
	if verifyToken == "" || subtle.ConstantTimeCompare([]byte(verifyToken), []byte(strings.TrimSpace(bodyToken))) != 1 {
		return ErrInvalidSig
	}
	if tsStr == "" {
		return ErrInvalidSig
	}
	tsSec, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		return ErrInvalidSig
	}
	replayKey := "feishu-tok:" + tsStr + ":" + nonce + ":" + hexSHA256(rawBody)
	if err := s.checkAndRecordReplay(replayKey, time.Unix(tsSec, 0).UTC()); err != nil {
		return err
	}
	return nil
}

func hexSHA256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
