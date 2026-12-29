package main

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/config"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/forge/github"
	"github.com/GeWuYou/mergerail/internal/forge/registry"
	"github.com/GeWuYou/mergerail/internal/httpresponse"
	"github.com/GeWuYou/mergerail/internal/store"
	"github.com/GeWuYou/mergerail/internal/store/postgres"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
	"github.com/GeWuYou/mergerail/internal/telemetry"
)

func assembleInfra(ctx context.Context, cfg config.Config, tracer *telemetry.Tracer, logger *slog.Logger) (store.Store, forge.Client, *httpresponse.Writer, error) {
	var st store.Store
	var err error
	if strings.EqualFold(strings.TrimSpace(cfg.Storage.Driver), "postgres") {
		st, err = postgres.Open(ctx, cfg.Storage.PostgresDSN)
	} else {
		st, err = sqlite.Open(ctx, cfg.SQLitePath)
	}
	if err != nil {
		return nil, nil, nil, err
	}
	httpClient := telemetry.WrapHTTPClient(nil, tracer, "forge-"+cfg.ForgeType)
	fc, err := registry.NewClient(cfg.ForgeType, cfg.ForgeURL, cfg.ForgeToken, httpClient)
	if err != nil {
		_ = st.Close()
		return nil, nil, nil, err
	}
	if cfg.HasGitHubAppAuth() {
		if ghClient, ok := fc.(*github.Client); ok {
			_, appErr := ghClient.WithAppAuth(github.AppAuthConfig{
				AppID:          cfg.GitHubAppID,
				InstallationID: cfg.GitHubAppInstallationID,
				PrivateKeyPEM:  cfg.GitHubAppPrivateKey,
				OnTokenRefreshed: func(cbCtx context.Context, installID int64, expiresAt time.Time) {
					_ = st.UpsertForgeInstallation(cbCtx, domain.ForgeInstallation{
						Provider:       forge.TypeGitHub,
						InstallationID: installID,
						AppID:          cfg.GitHubAppID,
						TokenExpiresAt: expiresAt,
						UpdatedAt:      time.Now().UTC(),
					})
				},
			})
			if appErr != nil {
				_ = st.Close()
				return nil, nil, nil, appErr
			}
		}
	}
	errWriter := httpresponse.NewWriter(logger)
	return st, fc, errWriter, nil
}
