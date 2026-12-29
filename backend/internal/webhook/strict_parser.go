package webhook

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/GeWuYou/mergerail/internal/forge"
)

// StrictForgeParser binds webhook header detection, signature/token verification,
// and payload parsing strictly to a single configured forge provider.
type StrictForgeParser struct {
	ForgeType string
}

// NewStrictForgeParser constructs a parser bound strictly to forgeType.
// Unrecognized forge types fail closed during verification and parsing.
func NewStrictForgeParser(forgeType string) StrictForgeParser {
	normalized, err := forge.ParseType(forgeType)
	if err != nil {
		return StrictForgeParser{ForgeType: strings.ToLower(strings.TrimSpace(forgeType))}
	}
	return StrictForgeParser{ForgeType: normalized}
}

// Detect extracts headers strictly for the bound forge provider without auto-detecting other forges.
func (p StrictForgeParser) Detect(headers http.Header) RequestMeta {
	switch p.ForgeType {
	case forge.TypeGitea:
		return RequestMeta{
			Provider:   forge.TypeGitea,
			Event:      strings.ToLower(strings.TrimSpace(headers.Get("X-Gitea-Event"))),
			EventType:  strings.ToLower(strings.TrimSpace(headers.Get("X-Gitea-Event-Type"))),
			DeliveryID: strings.TrimSpace(headers.Get("X-Gitea-Delivery")),
		}
	case forge.TypeForgejo:
		return RequestMeta{
			Provider:   forge.TypeForgejo,
			Event:      strings.ToLower(strings.TrimSpace(headers.Get("X-Forgejo-Event"))),
			EventType:  strings.ToLower(strings.TrimSpace(headers.Get("X-Forgejo-Event-Type"))),
			DeliveryID: strings.TrimSpace(headers.Get("X-Forgejo-Delivery")),
		}
	case forge.TypeGitHub:
		return RequestMeta{
			Provider:   forge.TypeGitHub,
			Event:      strings.ToLower(strings.TrimSpace(headers.Get("X-GitHub-Event"))),
			DeliveryID: strings.TrimSpace(headers.Get("X-GitHub-Delivery")),
		}
	case forge.TypeGitLab:
		return RequestMeta{
			Provider:   forge.TypeGitLab,
			Event:      normalizeGitLabEvent(headers.Get("X-Gitlab-Event")),
			DeliveryID: strings.TrimSpace(headers.Get("X-Gitlab-Event-UUID")),
		}
	default:
		return RequestMeta{Provider: p.ForgeType}
	}
}

// Verify strictly checks the signature or token header belonging to the bound forge provider.
func (p StrictForgeParser) Verify(_ RequestMeta, secret string, headers http.Header, body []byte) bool {
	switch p.ForgeType {
	case forge.TypeGitea:
		return VerifySignature(secret, body, headers.Get("X-Gitea-Signature"))
	case forge.TypeForgejo:
		return VerifySignature(secret, body, headers.Get("X-Forgejo-Signature"))
	case forge.TypeGitHub:
		return VerifySignature(secret, body, headers.Get("X-Hub-Signature-256"))
	case forge.TypeGitLab:
		return VerifyGitLabToken(secret, headers.Get("X-Gitlab-Token"))
	default:
		return false
	}
}

// Parse strictly decodes payloads according to the bound forge provider.
func (p StrictForgeParser) Parse(_, event, eventType string, body []byte) (ParsedWebhook, error) {
	switch p.ForgeType {
	case forge.TypeGitLab:
		return parseGitLabPayload(event, eventType, body)
	case forge.TypeGitea, forge.TypeForgejo, forge.TypeGitHub:
		return parseStandardPayload(p.ForgeType, event, eventType, body)
	default:
		return ParsedWebhook{}, fmt.Errorf("unsupported forge webhook provider %q", p.ForgeType)
	}
}
