package handler_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/backupfile"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/handler"
	"github.com/GeWuYou/mergerail/internal/policy"
	"github.com/GeWuYou/mergerail/internal/scheduler"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
)

type effectivePolicyForgeSpy struct {
	stubForge
	fileCalls     atomic.Int32
	listOpenCalls atomic.Int32
	repoTOML      string
}

func (f *effectivePolicyForgeSpy) GetFileContent(_ context.Context, _, _, filePath, _ string) ([]byte, bool, error) {
	f.fileCalls.Add(1)
	if filePath == ".mergerail.toml" && f.repoTOML != "" {
		return []byte(f.repoTOML), true, nil
	}
	return nil, false, nil
}

func (f *effectivePolicyForgeSpy) ListOpenPulls(_ context.Context, _, _ string) ([]forge.PullRequest, error) {
	f.listOpenCalls.Add(1)
	return nil, nil
}

func TestGetRepoEffectivePolicyProvenanceAndZeroPRListing(t *testing.T) {
	ctx := context.Background()
	st := sqlite.OpenTestPath(t, filepath.Join(t.TempDir(), "effective.db"))
	fc := &effectivePolicyForgeSpy{
		repoTOML: "enrollment_mode = \"auto_merge\"\nci_timeout_min = 55\n",
	}
	pm, err := policy.NewManager(ctx, st, fc, nil)
	if err != nil {
		t.Fatal(err)
	}
	dryRunFalse := false
	if _, err := pm.UpsertRepoOverride(ctx, domain.RepoOverride{
		RepoFullName: "acme/app",
		DryRun:       &dryRunFalse,
	}); err != nil {
		t.Fatal(err)
	}
	eng := scheduler.NewEngine(st, fc, pm, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv := handler.NewServer("v1.0.0", "http://forge", "admin-tok", st, pm, eng, nil)

	adminActor := &auth.Actor{
		Username:     "admin",
		Role:         auth.RoleAdmin,
		Capabilities: auth.CapabilitiesForRole(auth.RoleAdmin),
	}
	actCtx := auth.WithActor(ctx, adminActor)

	// 1. Default include_repo_file=true reads .mergerail.toml and NEVER lists open PRs.
	resp, err := srv.GetRepoEffectivePolicy(actCtx, generated.GetRepoEffectivePolicyRequestObject{
		Owner: "acme",
		Repo:  "app",
	})
	if err != nil {
		t.Fatalf("GetRepoEffectivePolicy: %v", err)
	}
	okResp, ok := resp.(generated.GetRepoEffectivePolicy200JSONResponse)
	if !ok {
		t.Fatalf("expected 200 response, got %T", resp)
	}
	if !okResp.RepoFilePresent || okResp.EffectivePolicy.EnrollmentMode != generated.EnrollmentModeAutoMerge {
		t.Fatalf("expected repo_file_present=true and auto_merge, got %+v", okResp)
	}
	if fc.listOpenCalls.Load() != 0 {
		t.Fatalf("effective-policy must NEVER call ListOpenPulls, got %d calls", fc.listOpenCalls.Load())
	}
	if okResp.BaseBranch != "main" || okResp.PoolName != "default" {
		t.Fatalf("unexpected branch/pool: %q / %q", okResp.BaseBranch, okResp.PoolName)
	}
	provByField := make(map[string]generated.PolicyFieldProvenanceSource, len(okResp.Provenance))
	for _, p := range okResp.Provenance {
		provByField[p.Field] = p.Source
	}
	if provByField["enrollment_mode"] != generated.PolicyFieldProvenanceSourceRepoFile ||
		provByField["dry_run"] != generated.PolicyFieldProvenanceSourceRepoOverride {
		t.Fatalf("unexpected provenance sources: enrollment=%q dry_run=%q", provByField["enrollment_mode"], provByField["dry_run"])
	}

	// 2. include_repo_file=false performs ZERO outbound Forge file calls.
	beforeFileCalls := fc.fileCalls.Load()
	includeFalse := false
	respLocal, err := srv.GetRepoEffectivePolicy(actCtx, generated.GetRepoEffectivePolicyRequestObject{
		Owner: "acme",
		Repo:  "app",
		Params: generated.GetRepoEffectivePolicyParams{
			IncludeRepoFile: &includeFalse,
		},
	})
	if err != nil {
		t.Fatalf("GetRepoEffectivePolicy(local): %v", err)
	}
	okLocal := respLocal.(generated.GetRepoEffectivePolicy200JSONResponse)
	if okLocal.RepoFilePresent || fc.fileCalls.Load() != beforeFileCalls {
		t.Fatalf("include_repo_file=false must skip forge calls: repoFile=%v fileCalls=%d->%d", okLocal.RepoFilePresent, beforeFileCalls, fc.fileCalls.Load())
	}

	// 3. Repo-scoped credential denied for outside repo.
	scopedActor := &auth.Actor{
		Username:     "scoped",
		Role:         auth.RoleViewer,
		Capabilities: auth.CapabilitiesForRole(auth.RoleViewer),
		AllowedRepos: []string{"other/*"},
	}
	respDenied, err := srv.GetRepoEffectivePolicy(auth.WithActor(ctx, scopedActor), generated.GetRepoEffectivePolicyRequestObject{
		Owner: "acme",
		Repo:  "app",
	})
	if err != nil {
		t.Fatalf("expected 403 JSON response, got err=%v", err)
	}
	if _, is403 := respDenied.(generated.GetRepoEffectivePolicy403JSONResponse); !is403 {
		t.Fatalf("expected 403 for outside-scope repo, got %T", respDenied)
	}
}

func TestRotateOffsiteBackupKeysHandlerAndAudit(t *testing.T) {
	ctx := context.Background()
	st := sqlite.OpenTestPath(t, filepath.Join(t.TempDir(), "rotate.db"))
	pm, err := policy.NewManager(ctx, st, stubForge{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	eng := scheduler.NewEngine(st, stubForge{}, pm, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))

	localDir := t.TempDir()
	oldKey := "old-key-1"
	newKey := "new-key-2"
	envOld, err := backupfile.EncryptBytes([]byte("sqlite-backup-data"), oldKey, backupfile.EnvelopeMeta{Filename: "a.db"})
	if err != nil {
		t.Fatal(err)
	}
	backend, err := backupfile.NewOffsiteBackend(backupfile.OffsiteConfig{Provider: "local", Endpoint: localDir})
	if err != nil {
		t.Fatal(err)
	}
	if err := backend.Put(ctx, "mergerail-backups/a.mrbackup.enc", bytes.NewReader(envOld), int64(len(envOld))); err != nil {
		t.Fatal(err)
	}

	mgr, err := backupfile.NewOffsiteManager(backupfile.OffsiteConfig{
		Enabled:                true,
		Provider:               "local",
		Endpoint:               localDir,
		Prefix:                 "mergerail-backups",
		EncryptionKey:          newKey,
		PreviousEncryptionKeys: []string{oldKey},
		RetentionCount:         10,
	}, st, t.TempDir(), filepath.Join(t.TempDir(), "mergerail.db"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	srv := handler.NewServer("v1.0.0", "http://forge", "admin-tok", st, pm, eng, nil).
		WithOffsiteBackupManager(mgr)

	adminActor := &auth.Actor{
		Username:     "admin",
		Role:         auth.RoleAdmin,
		Capabilities: auth.CapabilitiesForRole(auth.RoleAdmin),
	}
	actCtx := auth.WithActor(ctx, adminActor)

	// ListOffsiteBackups exposes key_id & previous_keys_count.
	listResp, err := srv.ListOffsiteBackups(actCtx, generated.ListOffsiteBackupsRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	listOK := listResp.(generated.ListOffsiteBackups200JSONResponse)
	if listOK.Status.KeyID == nil || *listOK.Status.KeyID != backupfile.ComputeKeyID(newKey) ||
		listOK.Status.PreviousKeysCount == nil || *listOK.Status.PreviousKeysCount != 1 {
		t.Fatalf("unexpected offsite backup status key metadata: %+v", listOK.Status)
	}

	// RotateOffsiteBackupKeys rotates the archive and records AuditActionOffsiteBackupKeysRotated.
	dryFalse := false
	rotResp, err := srv.RotateOffsiteBackupKeys(actCtx, generated.RotateOffsiteBackupKeysRequestObject{
		Body: &generated.OffsiteBackupRotateKeysRequest{DryRun: &dryFalse},
	})
	if err != nil {
		t.Fatal(err)
	}
	rotOK := rotResp.(generated.RotateOffsiteBackupKeys200JSONResponse)
	if rotOK.Scanned != 1 || rotOK.Rotated != 1 || rotOK.Failed != 0 || rotOK.KeyID != backupfile.ComputeKeyID(newKey) {
		t.Fatalf("unexpected rotate response: %+v", rotOK)
	}

	logs, _, err := st.ListSecurityAudits(ctx, domain.SecurityAuditFilter{
		Action: string(domain.AuditActionOffsiteBackupKeysRotated),
		Limit:  5,
	})
	if err != nil || len(logs) != 1 {
		t.Fatalf("expected 1 AuditActionOffsiteBackupKeysRotated audit log, got len=%d err=%v", len(logs), err)
	}
}
