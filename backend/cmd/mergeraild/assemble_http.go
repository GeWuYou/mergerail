package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/backupfile"
	"github.com/GeWuYou/mergerail/internal/chatops"
	"github.com/GeWuYou/mergerail/internal/config"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/handler"
	"github.com/GeWuYou/mergerail/internal/httpresponse"
	"github.com/GeWuYou/mergerail/internal/mcphttp"
	"github.com/GeWuYou/mergerail/internal/mcpserver"
	"github.com/GeWuYou/mergerail/internal/metrics"
	"github.com/GeWuYou/mergerail/internal/notify"
	"github.com/GeWuYou/mergerail/internal/policy"
	"github.com/GeWuYou/mergerail/internal/realtime"
	"github.com/GeWuYou/mergerail/internal/router"
	"github.com/GeWuYou/mergerail/internal/runnermon"
	"github.com/GeWuYou/mergerail/internal/scheduler"
	"github.com/GeWuYou/mergerail/internal/settings"
	"github.com/GeWuYou/mergerail/internal/store"
	"github.com/GeWuYou/mergerail/internal/telemetry"
	"github.com/GeWuYou/mergerail/internal/updater"
	"github.com/GeWuYou/mergerail/internal/webhook"
	"github.com/GeWuYou/mergerail/internal/webui"
)

func assembleHTTP(
	ctx context.Context,
	cfg config.Config,
	st store.Store,
	pm *policy.Manager,
	eng *scheduler.Engine,
	runnerMon *runnermon.Monitor,
	settingsMgr *settings.Manager,
	notifier *notify.WebhookNotifier,
	rtBroker *realtime.Broker,
	offsiteMgr *backupfile.OffsiteManager,
	tracer *telemetry.Tracer,
	errWriter *httpresponse.Writer,
	logger *slog.Logger,
) (*http.Server, *webhook.Handler, *realtime.PGFanout, error) {
	pgFanout, err := assemblePGRealtimeFanout(ctx, cfg, rtBroker, logger)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("initialize pg realtime fanout: %w", err)
	}
	upd := assembleUpdater(cfg, st, settingsMgr, notifier, rtBroker, logger)
	if eng != nil && rtBroker != nil {
		eng.WithOnReconciled(func() {
			rtBroker.Publish(realtime.TopicOverview, realtime.TopicAnalytics)
		})
	}
	if err := auth.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		return nil, nil, pgFanout, fmt.Errorf("configure trusted proxies: %w", err)
	}
	authSvc, err := assembleAuthService(cfg, st, settingsMgr, logger)
	if err != nil {
		return nil, nil, pgFanout, err
	}
	chatopsSvc := assembleChatOps(cfg, eng, st)
	sloRecorder := metrics.NewSLORecorder()
	apiSrv := handler.NewServer(version, cfg.ForgeURL, cfg.AdminToken, st, pm, eng, upd).
		WithForgeType(cfg.ForgeType).
		WithAuthService(authSvc).
		WithSettingsManager(settingsMgr).
		WithNotifier(notifier).
		WithRealtimeBroker(rtBroker).
		WithRunnerMonitor(runnerMon).
		WithOffsiteBackupManager(offsiteMgr).
		WithChatOpsService(chatopsSvc).
		WithRuntimeInfo(handler.RuntimeInfo{
			PublicURL:        cfg.PublicURL,
			ForgeURL:         cfg.ForgeURL,
			ForgePublicURL:   cfg.ForgePublicURL,
			SQLitePath:       cfg.SQLitePath,
			StorageDriver:    cfg.Storage.Driver,
			OTelEnabled:      cfg.OTEL.Enabled,
			OTelSampleRate:   cfg.OTEL.SampleRate,
			EnvPRStatusRepos: cfg.PRStatusRepos,
		})
	wh := assembleWebhookHandler(ctx, cfg, st, pm, eng, notifier, tracer, sloRecorder, errWriter, logger)
	apiSrv.WithWebhookReplayer(wh)
	var webHandler http.Handler
	if cfg.WebEnabled {
		webHandler = webui.NewHandler()
	}
	metricsHandler := metrics.NewHandlerWithOptions(version, cfg.ForgeType, st, pm, eng, metrics.Options{
		RunnerMonitor: runnerMon,
		SSEStats:      rtBroker,
		SLORecorder:   sloRecorder,
	})
	mcpSrv := mcpserver.New(handler.NewMCPBackend(apiSrv), version)
	mcpHandler := mcphttp.NewHandler(mcpSrv, apiSrv.AuthService(), logger).WithRealtimeBroker(rtBroker)
	ginEngine := router.New(apiSrv, wh, errWriter, router.Options{
		WebEnabled:     cfg.WebEnabled,
		WebHandler:     webHandler,
		MetricsEnabled: cfg.MetricsEnabled,
		MetricsHandler: metricsHandler,
		MCPHandler:     mcpHandler,
		TrustedProxies: cfg.TrustedProxies,
		Tracer:         tracer,
	})
	return &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           ginEngine,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}, wh, pgFanout, nil
}

func assemblePGRealtimeFanout(
	ctx context.Context,
	cfg config.Config,
	rtBroker *realtime.Broker,
	logger *slog.Logger,
) (*realtime.PGFanout, error) {
	if rtBroker == nil || !strings.EqualFold(strings.TrimSpace(cfg.Storage.Driver), "postgres") {
		return nil, nil
	}
	dsn := strings.TrimSpace(cfg.Storage.PostgresDSN)
	if dsn == "" {
		return nil, nil
	}
	fanout, err := realtime.NewPGFanout(realtime.PGFanoutConfig{
		DSN:        dsn,
		Channel:    realtime.DefaultPGFanoutChannel,
		InstanceID: cfg.Storage.InstanceID,
		Logger:     logger,
	}, rtBroker)
	if err != nil {
		return nil, err
	}
	fanout.Start(ctx)
	if logger != nil {
		logger.Info("postgresql LISTEN/NOTIFY realtime fanout enabled",
			"channel", realtime.DefaultPGFanoutChannel,
			"instance_id", cfg.Storage.InstanceID,
		)
	}
	return fanout, nil
}

func assembleChatOps(cfg config.Config, eng *scheduler.Engine, st store.Store) *chatops.Service {
	return chatops.NewService(chatops.Config{
		SlackSigningSecret:      cfg.ChatOps.SlackSigningSecret,
		FeishuVerificationToken: cfg.ChatOps.FeishuVerificationToken,
		FeishuSigningSecret:     cfg.ChatOps.FeishuSigningSecret,
		AllowedUsers:            cfg.ChatOps.AllowedUsers,
		ReplayWindow:            time.Duration(cfg.ChatOps.ReplayWindowSec) * time.Second,
	}, eng, st)
}

func assembleWebhookHandler(
	ctx context.Context,
	cfg config.Config,
	st store.Store,
	pm *policy.Manager,
	eng *scheduler.Engine,
	notifier *notify.WebhookNotifier,
	tracer *telemetry.Tracer,
	sloRecorder *metrics.SLORecorder,
	errWriter *httpresponse.Writer,
	logger *slog.Logger,
) *webhook.Handler {
	return webhook.NewHandler(cfg.WebhookSecret, engineWebhookBridge{engine: eng}, errWriter, logger).
		WithSecondarySecret(cfg.WebhookSecretSecondary).
		WithForgeType(cfg.ForgeType).
		WithAllowUnsigned(cfg.AllowUnsignedWebhooks).
		WithContext(ctx).
		WithRecorder(st).
		WithEventNotifier(notifier).
		WithTracer(tracer).
		WithOnProcessed(sloRecorder.ObserveWebhookProcessing).
		WithRepoFilter(func(r string) bool { return pm == nil || pm.Global().IsRepoAllowed(r) }).
		WithCommandHandler(func(cmdCtx context.Context, ev webhook.PRCommentEvent) {
			if eng == nil {
				return
			}
			eng.HandlePRCommentCommand(cmdCtx, scheduler.PRCommentCommandEvent{
				Owner:     ev.Owner,
				Repo:      ev.Repo,
				PRNumber:  ev.PRNumber,
				CommentID: ev.CommentID,
				Author:    ev.Author,
				Body:      ev.Body,
			})
		})
}

func assembleUpdater(
	cfg config.Config,
	st store.Store,
	settingsMgr *settings.Manager,
	notifier *notify.WebhookNotifier,
	rtBroker *realtime.Broker,
	logger *slog.Logger,
) *updater.Service {
	cleanupEnabled := cfg.UpdateCleanupEnabled
	upd := updater.NewService(updater.Options{
		Build: updater.BuildInfo{
			Version:   version,
			GitCommit: gitCommit,
			BuildTime: buildTime,
		},
		CheckEnabled:        cfg.UpdateCheckEnabled,
		CleanupOldArtifacts: &cleanupEnabled,
		Repo:                cfg.UpdateRepo,
		Channel:             cfg.UpdateChannel,
		GitHubToken:         cfg.UpdateGitHubToken,
		ExecutorURL:         cfg.UpdateExecutorURL,
		ExecutorToken:       cfg.UpdateExecutorToken,
		ExecutorMode:        cfg.UpdateExecutorMode,
		StateDir:            cfg.UpdateStateDir,
		Store:               st,
		Logger:              logger,
	})
	if settingsMgr != nil {
		cur := settingsMgr.Current()
		upd.ApplyRuntimeConfig(cur.UpdateCheckEnabled, cur.UpdateChannel, cur.UpdateCleanupOldArtifacts)
		settingsMgr.OnChange(func(s domain.SystemSettings) {
			upd.ApplyRuntimeConfig(s.UpdateCheckEnabled, s.UpdateChannel, s.UpdateCleanupOldArtifacts)
		})
	}
	if rtBroker != nil {
		upd.WithStatusChangeCallback(func() {
			rtBroker.Publish(realtime.TopicUpdate)
		})
	}
	if notifier != nil || rtBroker != nil {
		upd.WithUpdateAvailableCallback(func(latestVersion, latestTag, releaseURL string) {
			if rtBroker != nil {
				rtBroker.Publish(realtime.TopicUpdate)
			}
			if notifier != nil {
				notifier.Notify(
					domain.NotifyEventUpdateAvailable,
					fmt.Sprintf("New MergeRail release available: %s", latestTag),
					map[string]any{
						"version":     latestVersion,
						"tag":         latestTag,
						"release_url": releaseURL,
					},
				)
			}
		})
	}
	return upd
}

func assembleAuthService(
	cfg config.Config,
	st store.Store,
	settingsMgr *settings.Manager,
	logger *slog.Logger,
) (*auth.Service, error) {
	webAuthnEnabled := cfg.WebAuthnEnabled
	authSvc, authErr := auth.NewService(context.Background(), st, auth.Options{
		AdminToken:             cfg.AdminToken,
		JWTSecret:              cfg.JWTSecret,
		PublicURL:              cfg.PublicURL,
		ForgeType:              cfg.ForgeType,
		ForgeURL:               cfg.ForgeURL,
		ForgePublicURL:         cfg.ForgePublicURL,
		ForgeOAuthClientID:     cfg.ForgeOAuthClientID,
		ForgeOAuthClientSecret: cfg.ForgeOAuthClientSecret,
		ForgeOAuthProvider:     cfg.ForgeOAuthProvider,
		OIDCIssuerURL:          cfg.OIDCIssuerURL,
		OIDCAuthURL:            cfg.OIDCAuthURL,
		OIDCTokenURL:           cfg.OIDCTokenURL,
		OIDCUserInfoURL:        cfg.OIDCUserInfoURL,
		OIDCScopes:             cfg.OIDCScopes,
		TrustedOrigins:         cfg.TrustedOrigins,
		WebAuthnEnabled:        &webAuthnEnabled,
		WebAuthnRPID:           cfg.WebAuthnRPID,
		WebAuthnRPName:         cfg.WebAuthnRPName,
		WebAuthnRPOrigins:      cfg.WebAuthnRPOrigins,
		AccessTokenTTL:         time.Duration(cfg.AccessTokenTTLMin) * time.Minute,
		RefreshTokenTTL:        time.Duration(cfg.RefreshTokenTTLDays) * 24 * time.Hour,
		Logger:                 logger,
	})
	if authErr != nil {
		logger.Error("failed to initialize auth service", "error", authErr)
		return nil, fmt.Errorf("initialize auth service: %w", authErr)
	}
	if authSvc != nil && settingsMgr != nil {
		authSvc.WithSettingsProvider(settingsMgr)
	}
	return authSvc, nil
}
