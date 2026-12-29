// Package router wires MergeRail HTTP routes, authentication middleware, and error handlers.
package router

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/diagnostics"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/handler"
	"github.com/GeWuYou/mergerail/internal/httpresponse"
	"github.com/GeWuYou/mergerail/internal/requestid"
	"github.com/GeWuYou/mergerail/internal/telemetry"
	"github.com/GeWuYou/mergerail/internal/webhook"
	"github.com/GeWuYou/mergerail/internal/webui"
	"github.com/gin-gonic/gin"
)

// Options configures router middleware, metrics endpoint, remote MCP handler, and optional embedded SPA hosting.
type Options struct {
	WebEnabled     bool
	WebHandler     http.Handler
	MetricsEnabled bool
	MetricsHandler gin.HandlerFunc
	MCPHandler     interface{ RegisterRoutes(*gin.Engine) }
	TrustedProxies []string
	Tracer         *telemetry.Tracer
}

// New builds the Gin HTTP engine following Aruhaia's explicit middleware & strict-handler chain.
func New(
	apiServer *handler.Server,
	webhookHandler *webhook.Handler,
	errorWriter *httpresponse.Writer,
	opts Options,
) *gin.Engine {
	engine := gin.New()
	engine.ContextWithFallback = true
	if err := engine.SetTrustedProxies(opts.TrustedProxies); err != nil {
		_ = engine.SetTrustedProxies(nil)
	}
	var cspHashes []string
	if opts.WebEnabled {
		cspHashes = webui.InlineScriptCSPHashes()
	}
	engine.Use(
		requestid.MiddlewareWithErrorHandler(func(c *gin.Context, err error) {
			diagnostics.Log(c.Request.Context(), "request_id_generate", err)
			errorWriter.WriteError(c, http.StatusInternalServerError, "internal_error", "internal server error")
		}),
		telemetry.GinMiddleware(opts.Tracer),
		securityHeadersMiddleware(buildContentSecurityPolicy(cspHashes)),
		errorWriter.RequestLog(),
		errorWriter.Recovery(),
	)

	// Raw-body Gitea webhook receiver (outside OpenAPI JSON binding so HMAC sees exact bytes).
	if webhookHandler != nil {
		engine.POST("/webhook", func(c *gin.Context) {
			httpresponse.SetOperation(c, "HandleWebhook")
			webhookHandler.Handle(c)
		})
	}

	// Signature-verified two-way ChatOps interactive callbacks (raw body preserved for HMAC/SHA256 verification).
	if apiServer != nil {
		engine.POST("/api/v1/chatops/slack/interactions", apiServer.HandleSlackInteraction(errorWriter))
		engine.POST("/api/v1/chatops/feishu/interactions", apiServer.HandleFeishuInteraction(errorWriter))
	}

	// Optional Prometheus / OpenMetrics text endpoint (requires metrics.read capability when auth is enabled).
	if opts.MetricsEnabled && opts.MetricsHandler != nil {
		engine.GET("/metrics", metricsEndpointHandler(apiServer, errorWriter, opts.MetricsHandler))
	}

	// Browser redirect OAuth2 endpoints for Forge Authorization Code + PKCE flow (Gitea / Forgejo).
	if authSvc := apiServer.AuthService(); authSvc != nil {
		engine.GET("/api/v1/auth/oauth/forge/start", authSvc.StartForgeOAuth)
		engine.GET("/api/v1/auth/oauth/forge/callback", authSvc.HandleForgeCallback)
	}

	// Streamable HTTP /mcp + OAuth 2.1 Discovery & Authorization Server endpoints (own auth & origin checks).
	if opts.MCPHandler != nil {
		opts.MCPHandler.RegisterRoutes(engine)
	}

	// Auth middleware protects /api/v1/* except health/ready/auth lifecycle endpoints.
	engine.Use(adminAuthMiddleware(apiServer, errorWriter))

	// Authenticated Server-Sent Events invalidation stream (outside oapi-codegen JSON wrappers).
	streamHandler := apiServer.HandleStream(errorWriter)
	engine.GET("/api/v1/stream", func(c *gin.Context) {
		httpresponse.SetOperation(c, "StreamEvents")
		streamHandler(c)
	})

	strict := generated.NewStrictHandlerWithOptions(
		apiServer,
		[]generated.StrictMiddlewareFunc{operationDiagnosticMiddleware},
		strictServerOptions(errorWriter),
	)
	generated.RegisterHandlersWithOptions(engine, strict, generated.GinServerOptions{
		ErrorHandler: func(c *gin.Context, err error, _ int) {
			httpresponse.RecordRejection(c, "bad_request", err)
			errorWriter.WriteErrorWithDetails(
				c,
				http.StatusBadRequest,
				"bad_request",
				"invalid request parameters or body",
				httpresponse.MessageKeyForCode("bad_request"),
				requestErrorDetails(err),
			)
		},
	})

	engine.NoRoute(noRouteHandler(errorWriter, opts))

	return engine
}

const defaultContentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https: http:; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; object-src 'none'; base-uri 'self'"

func buildContentSecurityPolicy(inlineScriptHashes []string) string {
	if len(inlineScriptHashes) == 0 {
		return defaultContentSecurityPolicy
	}
	return strings.Replace(
		defaultContentSecurityPolicy,
		"script-src 'self'",
		"script-src 'self' "+strings.Join(inlineScriptHashes, " "),
		1,
	)
}

func securityHeadersMiddleware(csp string) gin.HandlerFunc {
	if csp == "" {
		csp = defaultContentSecurityPolicy
	}
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Content-Security-Policy", csp)
		if auth.IsRequestHTTPS(c.Request) {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		c.Next()
	}
}

func metricsEndpointHandler(apiServer *handler.Server, errorWriter *httpresponse.Writer, next gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		httpresponse.SetOperation(c, "GetMetrics")
		actor, err := apiServer.AuthenticateGin(c)
		if err != nil {
			if errors.Is(err, domain.ErrForbidden) {
				errorWriter.WriteError(c, http.StatusForbidden, "forbidden", "credential is not permitted")
				return
			}
			c.Header("WWW-Authenticate", "Bearer")
			errorWriter.WriteError(c, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		if err := auth.Authorize(actor, auth.CapMetricsRead); err != nil {
			errorWriter.WriteError(c, http.StatusForbidden, "forbidden", "metrics.read capability required")
			return
		}
		if len(actor.AllowedRepos) > 0 {
			errorWriter.WriteError(c, http.StatusForbidden, "forbidden", "repo-scoped credential cannot access instance-global metrics")
			return
		}
		next(c)
	}
}

func strictServerOptions(errorWriter *httpresponse.Writer) generated.StrictGinServerOptions {
	return generated.StrictGinServerOptions{
		RequestErrorHandlerFunc: func(c *gin.Context, err error) {
			httpresponse.RecordRejection(c, "bad_request", err)
			details := requestErrorDetails(err)
			errorWriter.WriteErrorWithDetails(c, http.StatusBadRequest, "bad_request", "invalid request parameters or body", httpresponse.MessageKeyForCode("bad_request"), details)
		},
		HandlerErrorFunc: func(c *gin.Context, err error) {
			writeDomainError(c, errorWriter, err)
		},
		ResponseErrorHandlerFunc: func(c *gin.Context, err error) {
			if c.Writer.Written() {
				httpresponse.RecordResponseWriteFailure(c, err)
				c.Abort()
				return
			}
			errorWriter.InternalError(c, err)
		},
	}
}

type domainErrorMapping struct {
	target  error
	status  int
	code    string
	message string
	authHdr bool
}

var domainErrorMappings = []domainErrorMapping{
	{domain.ErrInvalidPolicy, http.StatusBadRequest, "invalid_policy", "invalid policy or request configuration", false},
	{domain.ErrNotFound, http.StatusNotFound, "not_found", "requested resource was not found", false},
	{domain.ErrRoleNotFound, http.StatusNotFound, "role_not_found", "requested role was not found", false},
	{domain.ErrUserNotFound, http.StatusNotFound, "user_not_found", "requested user was not found", false},
	{domain.ErrVersionConflict, http.StatusConflict, "version_conflict", "resource was modified concurrently; refresh and retry", false},
	{domain.ErrAlreadyQueued, http.StatusConflict, "already_queued", "pull request is already in the merge queue", false},
	{domain.ErrPRNotOpen, http.StatusConflict, "pr_not_open", "pull request is not open", false},
	{domain.ErrRoleInUse, http.StatusConflict, "role_in_use", "role is still assigned to one or more users", false},
	{domain.ErrRoleAlreadyExists, http.StatusConflict, "role_already_exists", "a role with this slug already exists", false},
	{domain.ErrUserAlreadyExists, http.StatusConflict, "user_already_exists", "a user with this username already exists", false},
	{domain.ErrSelfDelete, http.StatusConflict, "self_delete_forbidden", "cannot delete your own account", false},
	{domain.ErrAdminLockout, http.StatusConflict, "admin_lockout", "built-in admin role must retain users.manage capability", false},
	{domain.ErrUnauthorized, http.StatusUnauthorized, "unauthorized", "authentication required", true},
	{domain.ErrSystemRoleProtected, http.StatusForbidden, "system_role_protected", "system role cannot be deleted or have its slug changed", false},
	{domain.ErrForbidden, http.StatusForbidden, "forbidden", "insufficient permissions for this operation", false},
	{domain.ErrPermissionDenied, http.StatusForbidden, "permission_denied", "upstream or resource permission denied", false},
	{domain.ErrActiveHeadExists, http.StatusConflict, "active_head_exists", "another pull request is already active at the head of this queue", false},
	{domain.ErrMergeConflict, http.StatusConflict, "merge_conflict", "pull request has merge conflicts", false},
	{domain.ErrProtectionBlocked, http.StatusConflict, "protection_blocked", "branch protection rules blocked this operation", false},
	{domain.ErrHeadDrift, http.StatusConflict, "head_drift", "pull request head sha drifted", false},
	{domain.ErrLastAdmin, http.StatusConflict, "last_admin", "cannot disable, demote, or delete the last active administrator", false},
	{domain.ErrUpstreamUnavailable, http.StatusBadGateway, "upstream_unavailable", "upstream forge service is temporarily unavailable", false},
	{domain.ErrServiceUnavailable, http.StatusServiceUnavailable, "service_unavailable", "service component is temporarily unavailable", false},
	{domain.ErrUpstreamTimeout, http.StatusGatewayTimeout, "upstream_timeout", "upstream forge request timed out", false},
}

func writeDomainError(c *gin.Context, errorWriter *httpresponse.Writer, err error) {
	for _, m := range domainErrorMappings {
		if errors.Is(err, m.target) {
			httpresponse.RecordRejection(c, m.code, err)
			if m.authHdr {
				c.Header("WWW-Authenticate", "Bearer")
			}
			errorWriter.WriteError(c, m.status, m.code, m.message)
			return
		}
	}
	errorWriter.InternalError(c, err)
}

func noRouteHandler(errorWriter *httpresponse.Writer, opts Options) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := c.Request.URL.Path
		if strings.HasPrefix(p, "/api/") || p == "/webhook" || strings.HasPrefix(p, "/webhook/") || p == "/metrics" ||
			p == "/mcp" || strings.HasPrefix(p, "/mcp/") ||
			strings.HasPrefix(p, "/oauth/") || strings.HasPrefix(p, "/.well-known/") {
			errorWriter.WriteError(c, http.StatusNotFound, "not_found", "route not found")
			return
		}
		if opts.WebEnabled && opts.WebHandler != nil {
			opts.WebHandler.ServeHTTP(c.Writer, c.Request)
			return
		}
		errorWriter.WriteError(c, http.StatusNotFound, "not_found", "not found")
	}
}

func operationDiagnosticMiddleware(next generated.StrictHandlerFunc, operationID string) generated.StrictHandlerFunc {
	return func(c *gin.Context, request any) (any, error) {
		httpresponse.SetOperation(c, operationID)
		response, err := next(c, request)
		httpresponse.RecordResponseCode(c, response)
		return response, err
	}
}

func requestErrorDetails(err error) []httpresponse.ErrorDetail {
	if err == nil {
		return nil
	}
	location := "body"
	path := ""
	code := "invalid_parameter"
	var typeErr *json.UnmarshalTypeError
	var syntaxErr *json.SyntaxError
	switch {
	case errors.As(err, &typeErr):
		path = typeErr.Field
		code = "invalid_type"
	case errors.As(err, &syntaxErr):
		code = "invalid_json"
	}
	return []httpresponse.ErrorDetail{{
		Location:   location,
		Path:       path,
		Code:       code,
		Message:    "invalid request parameters or body",
		MessageKey: httpresponse.MessageKeyForCode("bad_request"),
	}}
}

func adminAuthMiddleware(apiServer *handler.Server, errorWriter *httpresponse.Writer) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := c.Request.URL.Path
		if !strings.HasPrefix(p, "/api/v1/") {
			c.Next()
			return
		}
		switch p {
		case "/api/v1/health", "/api/v1/ready",
			"/api/v1/auth/login", "/api/v1/auth/refresh", "/api/v1/auth/logout", "/api/v1/auth/me",
			"/api/v1/auth/oauth/forge/start", "/api/v1/auth/oauth/forge/callback",
			"/api/v1/auth/passkeys/login/begin", "/api/v1/auth/passkeys/login/finish",
			"/api/v1/auth/cli/start", "/api/v1/auth/cli/exchange",
			"/api/v1/auth/cli/poll", "/api/v1/auth/cli/refresh",
			"/api/v1/chatops/slack/interactions", "/api/v1/chatops/feishu/interactions":
			c.Next()
			return
		}
		actor, err := apiServer.AuthenticateGin(c)
		if err != nil {
			if errors.Is(err, domain.ErrForbidden) {
				errorWriter.WriteError(c, http.StatusForbidden, "forbidden", "credential is not permitted")
				return
			}
			c.Header("WWW-Authenticate", "Bearer")
			errorWriter.WriteError(c, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		auth.SetGinActor(c, actor)
		c.Next()
	}
}
