package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
)

type mcpResourceTemplate struct {
	URITemplate string          `json:"uriTemplate"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	MimeType    string          `json:"mimeType"`
	requiredCap auth.Capability `json:"-"`
}

func mcpResourceTemplateDefinitions() []mcpResourceTemplate {
	return []mcpResourceTemplate{
		{
			URITemplate: "mergerail://repos/{owner}/{repo}/queue",
			Name:        "Repository Merge Queue",
			Description: "Live merge queue state, active head, speculative batches, and waiting PRs for a specific repository.",
			MimeType:    "application/json",
			requiredCap: auth.CapQueuesRead,
		},
		{
			URITemplate: "mergerail://repos/{owner}/{repo}/prs/{number}",
			Name:        "Pull Request Queue Diagnostics",
			Description: "Detailed queue attempt timeline, CI observations, and blocker diagnostics for a specific pull request.",
			MimeType:    "application/json",
			requiredCap: auth.CapQueuesRead,
		},
	}
}

func handleResourceTemplatesList(ctx context.Context) map[string]any {
	all := mcpResourceTemplateDefinitions()
	actor := auth.ActorFromContext(ctx)
	if actor == nil {
		return map[string]any{"resourceTemplates": all}
	}
	visible := make([]mcpResourceTemplate, 0, len(all))
	for _, tpl := range all {
		if tpl.requiredCap == "" || auth.Authorize(actor, tpl.requiredCap) == nil {
			visible = append(visible, tpl)
		}
	}
	return map[string]any{"resourceTemplates": visible}
}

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
		return s.handleDynamicTemplateResourceRead(ctx, uri)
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

func (s *Server) handleDynamicTemplateResourceRead(ctx context.Context, uri string) (map[string]any, *rpcError) {
	rest, ok := strings.CutPrefix(uri, "mergerail://repos/")
	if !ok {
		return nil, &rpcError{Code: -32602, Message: "unknown resource uri: " + uri}
	}
	if err := authorizeResource(ctx, mcpResource{URI: uri, requiredCap: auth.CapQueuesRead}); err != nil {
		return nil, classifyRPCError("resources/read", err)
	}
	if s.client == nil {
		return nil, &rpcError{Code: -32603, Message: "backend client is not configured"}
	}
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	var (
		data any
		err  error
	)
	switch {
	case len(parts) == 3 && parts[2] == "queue":
		data, err = s.client.GetRepoQueue(ctx, parts[0], parts[1])
	case len(parts) == 4 && parts[2] == "prs":
		prNum, pErr := strconv.Atoi(parts[3])
		if pErr != nil || prNum <= 0 {
			return nil, &rpcError{Code: -32602, Message: "invalid pull request number in resource uri: " + uri}
		}
		data, err = s.client.QueueItemDiagnostics(ctx, parts[0], parts[1], prNum, "")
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
