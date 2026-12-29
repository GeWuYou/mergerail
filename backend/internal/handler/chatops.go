package handler

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/chatops"
	"github.com/GeWuYou/mergerail/internal/diagnostics"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/httpresponse"
	"github.com/gin-gonic/gin"
)

const maxChatOpsBodyBytes = 1 << 20

// WithChatOpsService attaches the signed two-way Slack & Feishu interactive callback service.
func (s *Server) WithChatOpsService(svc *chatops.Service) *Server {
	s.chatops = svc
	return s
}

// GetChatOpsStatus returns redacted readiness metadata for two-way Slack & Feishu ChatOps.
func (s *Server) GetChatOpsStatus(ctx context.Context, _ generated.GetChatOpsStatusRequestObject) (generated.GetChatOpsStatusResponseObject, error) {
	reqCtx := requestContext(ctx)
	if _, err := s.authorizeGlobal(ctx, auth.CapUsersManage); err != nil {
		if isErr(err, domain.ErrForbidden) {
			return generated.GetChatOpsStatus403JSONResponse(buildErrorResponse(reqCtx, "forbidden", err.Error())), nil
		}
		return nil, err
	}
	baseURL := s.resolvePublicBaseURL(ctx)
	st := s.chatops.Status(baseURL)
	return generated.GetChatOpsStatus200JSONResponse{
		SlackEnabled:      st.SlackEnabled,
		FeishuEnabled:     st.FeishuEnabled,
		SlackCallbackURL:  st.SlackCallbackURL,
		FeishuCallbackURL: st.FeishuCallbackURL,
		ReplayWindowSec:   st.ReplayWindowSec,
		AllowedUsersCount: st.AllowedUsersCount,
		SupportedActions:  nonNilStringSlice(st.SupportedActions),
	}, nil
}

// HandleSlackInteraction serves POST /api/v1/chatops/slack/interactions with raw-body HMAC verification.
func (s *Server) HandleSlackInteraction(errorWriter *httpresponse.Writer) gin.HandlerFunc {
	return func(c *gin.Context) {
		httpresponse.SetOperation(c, "HandleSlackInteraction")
		if s.chatops == nil {
			errorWriter.WriteError(c, http.StatusServiceUnavailable, "chatops_unavailable", "chatops service is not configured")
			return
		}
		raw, err := io.ReadAll(io.LimitReader(c.Request.Body, maxChatOpsBodyBytes+1))
		if err != nil || len(raw) > maxChatOpsBodyBytes {
			errorWriter.WriteError(c, http.StatusBadRequest, "bad_request", "unable to read slack interaction body")
			return
		}
		act, err := s.chatops.VerifyAndParseSlack(c.Request.Header, raw)
		if err != nil {
			writeChatOpsError(c, errorWriter, err)
			return
		}
		reqCtx := requestContext(c)
		res, err := s.chatops.ExecuteAction(reqCtx, act, c.ClientIP(), diagnostics.RequestID(reqCtx))
		if err != nil {
			writeChatOpsError(c, errorWriter, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"response_type": "ephemeral",
			"text":          res.Message,
			"ok":            res.OK,
			"action":        res.Action,
			"repo":          res.Repo,
			"pr_number":     res.PR,
		})
	}
}

// HandleFeishuInteraction serves POST /api/v1/chatops/feishu/interactions with signature & replay verification.
func (s *Server) HandleFeishuInteraction(errorWriter *httpresponse.Writer) gin.HandlerFunc {
	return func(c *gin.Context) {
		httpresponse.SetOperation(c, "HandleFeishuInteraction")
		if s.chatops == nil {
			errorWriter.WriteError(c, http.StatusServiceUnavailable, "chatops_unavailable", "chatops service is not configured")
			return
		}
		raw, err := io.ReadAll(io.LimitReader(c.Request.Body, maxChatOpsBodyBytes+1))
		if err != nil || len(raw) > maxChatOpsBodyBytes {
			errorWriter.WriteError(c, http.StatusBadRequest, "bad_request", "unable to read feishu interaction body")
			return
		}
		outcome, err := s.chatops.VerifyAndParseFeishu(c.Request.Header, raw)
		if err != nil {
			writeChatOpsError(c, errorWriter, err)
			return
		}
		if outcome.Challenge != "" {
			c.JSON(http.StatusOK, gin.H{"challenge": outcome.Challenge})
			return
		}
		if outcome.Action == nil {
			errorWriter.WriteError(c, http.StatusBadRequest, "invalid_action", "missing feishu action payload")
			return
		}
		reqCtx := requestContext(c)
		res, err := s.chatops.ExecuteAction(reqCtx, *outcome.Action, c.ClientIP(), diagnostics.RequestID(reqCtx))
		if err != nil {
			writeChatOpsError(c, errorWriter, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"toast": gin.H{
				"type":    "success",
				"content": res.Message,
			},
			"ok":        res.OK,
			"action":    res.Action,
			"repo":      res.Repo,
			"pr_number": res.PR,
		})
	}
}

func writeChatOpsError(c *gin.Context, errorWriter *httpresponse.Writer, err error) {
	switch {
	case errors.Is(err, chatops.ErrNotConfigured):
		errorWriter.WriteError(c, http.StatusServiceUnavailable, "chatops_not_configured", "chatops provider is not configured")
	case errors.Is(err, chatops.ErrInvalidSig), errors.Is(err, chatops.ErrReplayDetected):
		errorWriter.WriteError(c, http.StatusUnauthorized, "invalid_signature", err.Error())
	case errors.Is(err, chatops.ErrUnauthorizedOp), errors.Is(err, domain.ErrForbidden):
		errorWriter.WriteError(c, http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, chatops.ErrInvalidAction), errors.Is(err, domain.ErrInvalidPolicy):
		errorWriter.WriteError(c, http.StatusBadRequest, "invalid_action", err.Error())
	case errors.Is(err, domain.ErrNotFound):
		errorWriter.WriteError(c, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, domain.ErrPRNotOpen), errors.Is(err, domain.ErrVersionConflict):
		errorWriter.WriteError(c, http.StatusConflict, "conflict", err.Error())
	default:
		errorWriter.InternalError(c, err)
	}
}
