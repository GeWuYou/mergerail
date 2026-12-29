package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
)

type mcpResource struct {
	URI         string          `json:"uri"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	MimeType    string          `json:"mimeType"`
	requiredCap auth.Capability `json:"-"`
}

type mcpResourceContent struct {
	URI      string `json:"uri"`
	MimeType string `json:"mimeType"`
	Text     string `json:"text"`
}

func mcpResourceDefinitions() []mcpResource {
	return []mcpResource{
		{
			URI:         "mergerail://overview",
			Name:        "MergeRail Overview",
			Description: "Live merge queue overview, active/queued counts, 24h throughput, and runner pool status.",
			MimeType:    "application/json",
			requiredCap: auth.CapDashboardRead,
		},
		{
			URI:         "mergerail://policy/global",
			Name:        "Global Merge Queue Policy",
			Description: "Current global runtime policy configuration and CAS version.",
			MimeType:    "application/json",
			requiredCap: auth.CapPoliciesRead,
		},
		{
			URI:         "mergerail://queues",
			Name:        "Active Merge Queues",
			Description: "All active repository merge queues, active heads, batches, and waiting items.",
			MimeType:    "application/json",
			requiredCap: auth.CapQueuesRead,
		},
		{
			URI:         "mergerail://runners",
			Name:        "Live Forge Runner Topology",
			Description: "Cached live Forge Actions runner inventory, label capacity, and job backlogs.",
			MimeType:    "application/json",
			requiredCap: auth.CapDashboardRead,
		},
	}
}

func findMCPResource(uri string) (mcpResource, bool) {
	for _, res := range mcpResourceDefinitions() {
		if res.URI == uri {
			return res, true
		}
	}
	return mcpResource{}, false
}

func authorizeResource(ctx context.Context, res mcpResource) error {
	actor := auth.ActorFromContext(ctx)
	if actor == nil || res.requiredCap == "" {
		return nil
	}
	if auth.Authorize(actor, res.requiredCap) != nil {
		return fmt.Errorf("403 forbidden: %w: missing capability %s", domain.ErrForbidden, res.requiredCap)
	}
	return nil
}

func handleResourcesList(ctx context.Context) map[string]any {
	all := mcpResourceDefinitions()
	actor := auth.ActorFromContext(ctx)
	if actor == nil {
		return map[string]any{"resources": all}
	}
	visible := make([]mcpResource, 0, len(all))
	for _, res := range all {
		if res.requiredCap == "" || auth.Authorize(actor, res.requiredCap) == nil {
			visible = append(visible, res)
		}
	}
	return map[string]any{
		"resources": visible,
	}
}

func (s *Server) handleResourcesRead(ctx context.Context, rawParams json.RawMessage) (map[string]any, *rpcError) {
	var params struct {
		URI string `json:"uri"`
	}
	if err := json.Unmarshal(rawParams, &params); err != nil {
		return nil, &rpcError{Code: -32602, Message: "invalid resources/read params: " + err.Error()}
	}
	uri := strings.TrimSpace(params.URI)
	if uri == "" {
		return nil, &rpcError{Code: -32602, Message: "uri is required"}
	}
	resDef, ok := findMCPResource(uri)
	if !ok {
		return nil, &rpcError{Code: -32602, Message: "unknown resource uri: " + uri}
	}
	if err := authorizeResource(ctx, resDef); err != nil {
		return nil, classifyRPCError("resources/read", err)
	}
	if s.client == nil {
		return nil, &rpcError{Code: -32603, Message: "backend client is not configured"}
	}

	var (
		data any
		err  error
	)
	switch uri {
	case "mergerail://overview":
		data, err = s.client.Overview(ctx)
	case "mergerail://policy/global":
		data, err = s.client.GetGlobalPolicy(ctx)
	case "mergerail://queues":
		data, err = s.client.ListQueues(ctx)
	case "mergerail://runners":
		data, err = s.client.ListRunners(ctx)
	default:
		return nil, &rpcError{Code: -32602, Message: "unknown resource uri: " + uri}
	}
	if err != nil {
		return nil, classifyRPCError("resources/read", err)
	}
	pretty, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return nil, &rpcError{Code: -32603, Message: err.Error()}
	}
	return map[string]any{
		"contents": []mcpResourceContent{
			{
				URI:      uri,
				MimeType: "application/json",
				Text:     string(pretty),
			},
		},
	}, nil
}
