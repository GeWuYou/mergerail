// Package chatops implements signed two-way Slack and Feishu interactive callbacks with replay protection,
// allowlist/RBAC authorization, queue action execution, and security audit logging.
package chatops

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
)

// SupportedActions enumerates the queue actions executable via two-way ChatOps callbacks.
var SupportedActions = []string{"hold", "unhold", "retry", "dequeue"}

// Sentinel errors returned by callback verification and authorization.
var (
	ErrNotConfigured  = errors.New("chatops provider is not configured")
	ErrInvalidSig     = errors.New("chatops signature verification failed")
	ErrReplayDetected = errors.New("chatops request expired or replayed")
	ErrUnauthorizedOp = errors.New("chatops user is not permitted to perform queue actions")
	ErrInvalidAction  = errors.New("unsupported or malformed chatops action payload")
)

// QueueController abstracts the scheduler operations invocable from interactive ChatOps callbacks.
type QueueController interface {
	ManualHold(ctx context.Context, owner, repo string, prNumber int) error
	ManualUnhold(ctx context.Context, owner, repo string, prNumber int) error
	ManualRetry(ctx context.Context, owner, repo string, prNumber int) error
	ManualDequeue(ctx context.Context, owner, repo string, prNumber int, reason string) error
}

// Config configures signed Slack & Feishu interactive callbacks.
type Config struct {
	SlackSigningSecret      string
	FeishuVerificationToken string
	FeishuSigningSecret     string
	AllowedUsers            []string
	ReplayWindow            time.Duration
}

// ActionRequest represents one verified, parsed interactive ChatOps action.
type ActionRequest struct {
	Provider string
	UserID   string
	UserName string
	Action   string // "hold" | "unhold" | "retry" | "dequeue"
	Repo     string
	PRNumber int
}

// ActionResult summarizes the outcome of executing an interactive ChatOps action.
type ActionResult struct {
	OK      bool   `json:"ok"`
	Action  string `json:"action"`
	Repo    string `json:"repo"`
	PR      int    `json:"pr_number"`
	Message string `json:"message"`
}

const defaultMaxReplayEntries = 4096

// Service verifies signed callbacks, prevents replays, checks authorization, executes queue actions,
// and appends security audit records.
type Service struct {
	cfg     Config
	queue   QueueController
	store   store.Store
	now     func() time.Time
	allowed map[string]struct{}

	replayMu         sync.Mutex
	replaySeen       map[string]time.Time
	maxReplayEntries int
}

// NewService constructs a ChatOps interactive callback service.
func NewService(cfg Config, queue QueueController, st store.Store) *Service {
	if cfg.ReplayWindow <= 0 {
		cfg.ReplayWindow = 5 * time.Minute
	}
	allowed := make(map[string]struct{}, len(cfg.AllowedUsers))
	for _, u := range cfg.AllowedUsers {
		if norm := strings.ToLower(strings.TrimSpace(u)); norm != "" {
			allowed[norm] = struct{}{}
		}
	}
	return &Service{
		cfg:              cfg,
		queue:            queue,
		store:            st,
		now:              func() time.Time { return time.Now().UTC() },
		allowed:          allowed,
		replaySeen:       make(map[string]time.Time),
		maxReplayEntries: defaultMaxReplayEntries,
	}
}

// Status returns a redacted readiness snapshot for Settings UI, CLI, and MCP.
func (s *Service) Status(publicBaseURL string) domain.ChatOpsStatus {
	base := strings.TrimRight(strings.TrimSpace(publicBaseURL), "/")
	slackURL := "/api/v1/chatops/slack/interactions"
	feishuURL := "/api/v1/chatops/feishu/interactions"
	if base != "" {
		slackURL = base + slackURL
		feishuURL = base + feishuURL
	}
	if s == nil {
		return domain.ChatOpsStatus{
			SlackCallbackURL:  slackURL,
			FeishuCallbackURL: feishuURL,
			ReplayWindowSec:   300,
			SupportedActions:  append([]string(nil), SupportedActions...),
		}
	}
	return domain.ChatOpsStatus{
		SlackEnabled:      strings.TrimSpace(s.cfg.SlackSigningSecret) != "",
		FeishuEnabled:     strings.TrimSpace(s.cfg.FeishuSigningSecret) != "" || strings.TrimSpace(s.cfg.FeishuVerificationToken) != "",
		SlackCallbackURL:  slackURL,
		FeishuCallbackURL: feishuURL,
		ReplayWindowSec:   int(s.cfg.ReplayWindow.Seconds()),
		AllowedUsersCount: len(s.allowed),
		SupportedActions:  append([]string(nil), SupportedActions...),
	}
}

func (s *Service) checkAndRecordReplay(replayKey string, reqTime time.Time) error {
	now := s.now().UTC()
	delta := now.Sub(reqTime.UTC())
	if delta < 0 {
		delta = -delta
	}
	if delta > s.cfg.ReplayWindow {
		return fmt.Errorf("%w: timestamp outside %s window", ErrReplayDetected, s.cfg.ReplayWindow)
	}
	s.replayMu.Lock()
	defer s.replayMu.Unlock()
	if exp, seen := s.replaySeen[replayKey]; seen && now.Before(exp) {
		return fmt.Errorf("%w: duplicate callback replay", ErrReplayDetected)
	}
	limit := s.maxReplayEntries
	if limit <= 0 {
		limit = defaultMaxReplayEntries
	}
	if len(s.replaySeen) >= limit {
		s.evictReplayCacheLocked(now, limit)
	}
	s.replaySeen[replayKey] = now.Add(s.cfg.ReplayWindow * 2)
	return nil
}

func (s *Service) evictReplayCacheLocked(now time.Time, limit int) {
	for k, exp := range s.replaySeen {
		if !now.Before(exp) {
			delete(s.replaySeen, k)
		}
	}
	for len(s.replaySeen) >= limit {
		evictKey := ""
		var evictExp time.Time
		for k, exp := range s.replaySeen {
			if evictKey == "" || exp.Before(evictExp) || (exp.Equal(evictExp) && k < evictKey) {
				evictKey = k
				evictExp = exp
			}
		}
		if evictKey == "" {
			break
		}
		delete(s.replaySeen, evictKey)
	}
}

func (s *Service) authorizeUser(req ActionRequest) (*auth.Actor, error) {
	if len(s.allowed) == 0 {
		return nil, fmt.Errorf("%w: authorization required (MERGERAIL_CHATOPS_ALLOWED_USERS is empty)", ErrUnauthorizedOp)
	}
	userID := strings.ToLower(strings.TrimSpace(req.UserID))
	if userID == "" {
		return nil, fmt.Errorf("%w: missing immutable provider user id", ErrUnauthorizedOp)
	}
	if _, ok := s.allowed[userID]; !ok {
		return nil, ErrUnauthorizedOp
	}
	display := strings.TrimSpace(req.UserName)
	if display == "" {
		display = strings.TrimSpace(req.UserID)
	}
	if display == "" {
		display = req.Provider + ":unknown"
	}
	actor := &auth.Actor{
		UserID:       req.Provider + ":" + strings.TrimSpace(req.UserID),
		Username:     display,
		Role:         auth.RoleOperator,
		Capabilities: auth.CapabilitiesForRole(auth.RoleOperator),
		AuthMethod:   "chatops_" + req.Provider,
	}
	if err := auth.Authorize(actor, auth.CapQueuesOperate); err != nil {
		return nil, ErrUnauthorizedOp
	}
	return actor, nil
}

// ExecuteAction authorizes, executes, and audits one verified interactive ChatOps queue action.
func (s *Service) ExecuteAction(ctx context.Context, req ActionRequest, ip, requestID string) (ActionResult, error) {
	action := strings.ToLower(strings.TrimSpace(req.Action))
	owner, repoName, ok := splitRepo(req.Repo)
	if !ok || req.PRNumber <= 0 {
		return ActionResult{}, fmt.Errorf("%w: valid repo (owner/repo) and pr_number are required", ErrInvalidAction)
	}
	fullName := owner + "/" + repoName
	actor, err := s.authorizeUser(req)
	if err != nil {
		s.audit(ctx, req, action, fullName, domain.AuditResultDenied, ip, requestID, "ChatOps action denied: unauthorized user")
		return ActionResult{}, err
	}
	if s.queue == nil {
		return ActionResult{}, domain.ErrServiceUnavailable
	}
	opCtx := auth.WithActor(ctx, actor)
	var opErr error
	var msg string
	switch action {
	case "hold":
		opErr = s.queue.ManualHold(opCtx, owner, repoName, req.PRNumber)
		msg = fmt.Sprintf("Placed %s#%d on hold via %s ChatOps", fullName, req.PRNumber, req.Provider)
	case "unhold":
		opErr = s.queue.ManualUnhold(opCtx, owner, repoName, req.PRNumber)
		msg = fmt.Sprintf("Removed hold from %s#%d via %s ChatOps", fullName, req.PRNumber, req.Provider)
	case "retry":
		opErr = s.queue.ManualRetry(opCtx, owner, repoName, req.PRNumber)
		msg = fmt.Sprintf("Retried %s#%d via %s ChatOps", fullName, req.PRNumber, req.Provider)
	case "dequeue":
		opErr = s.queue.ManualDequeue(opCtx, owner, repoName, req.PRNumber, fmt.Sprintf("Dequeued via %s ChatOps by %s", req.Provider, actor.Username))
		msg = fmt.Sprintf("Dequeued %s#%d via %s ChatOps", fullName, req.PRNumber, req.Provider)
	default:
		return ActionResult{}, fmt.Errorf("%w: unsupported action %q", ErrInvalidAction, req.Action)
	}
	if opErr != nil {
		s.audit(ctx, req, action, fullName, domain.AuditResultFailed, ip, requestID,
			fmt.Sprintf("ChatOps %s failed for %s#%d: %v", action, fullName, req.PRNumber, opErr))
		return ActionResult{}, opErr
	}
	s.audit(ctx, req, action, fullName, domain.AuditResultSuccess, ip, requestID, msg)
	return ActionResult{
		OK:      true,
		Action:  action,
		Repo:    fullName,
		PR:      req.PRNumber,
		Message: msg,
	}, nil
}

func (s *Service) audit(
	ctx context.Context,
	req ActionRequest,
	action, fullName string,
	result domain.SecurityAuditResult,
	ip, requestID, summary string,
) {
	if s.store == nil {
		return
	}
	actorName := strings.TrimSpace(req.UserName)
	if actorName == "" {
		actorName = strings.TrimSpace(req.UserID)
	}
	_ = s.store.AppendSecurityAudit(ctx, domain.SecurityAuditLog{
		Category:   domain.AuditCategoryRepo,
		Action:     domain.AuditActionChatOpsAction,
		Result:     result,
		ActorType:  domain.AuditActorUser,
		ActorID:    req.Provider + ":" + strings.TrimSpace(req.UserID),
		ActorName:  actorName,
		TargetType: "pull_request",
		TargetID:   fmt.Sprintf("%s#%d", fullName, req.PRNumber),
		IPAddress:  ip,
		RequestID:  requestID,
		Summary:    summary,
		SummaryKey: "audit_summary.chatops_action",
		SummaryParams: map[string]string{
			"provider": req.Provider,
			"action":   action,
			"repo":     fullName,
			"pr":       fmt.Sprintf("%d", req.PRNumber),
			"user":     actorName,
		},
		MetadataJSON: auth.MarshalAuditMetadata(map[string]any{
			"provider":  req.Provider,
			"action":    action,
			"repo":      fullName,
			"pr_number": req.PRNumber,
			"user_id":   req.UserID,
			"user_name": actorName,
			"result":    result,
		}),
	})
}

func splitRepo(raw string) (string, string, bool) {
	owner, repo, ok := strings.Cut(strings.TrimSpace(raw), "/")
	if !ok {
		return "", "", false
	}
	owner = strings.TrimSpace(owner)
	repo = strings.TrimSpace(repo)
	if owner == "" || repo == "" || strings.Contains(repo, "/") {
		return "", "", false
	}
	return owner, repo, true
}
