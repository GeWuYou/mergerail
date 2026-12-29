package sqlite

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
)

func TestWave2MergeCommitSHAPersistenceAndBackupPerms(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "mergerail.db")
	st, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	now := time.Now().UTC()
	item, err := st.UpsertQueueItem(ctx, domain.QueueItem{
		RepoFullName: "acme/app", PRNumber: 42, BaseBranch: "main", HeadBranch: "feat/x", HeadSHA: "head-111",
		State: domain.StateMerging, EnqueuedAt: now, StateEnteredAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("UpsertQueueItem: %v", err)
	}
	item.State = domain.StateMerged
	item.MergedByQueue = true
	item.MergeCommitSHA = "merge-commit-999"
	item.CompletedAt = now
	if err := st.UpdateQueueItem(ctx, item); err != nil {
		t.Fatalf("UpdateQueueItem: %v", err)
	}
	hist, total, err := st.ListTerminalQueueItems(ctx, store.HistoryFilter{RepoFullName: "acme/app", Limit: 10})
	if err != nil || total != 1 || len(hist) != 1 || hist[0].MergeCommitSHA != "merge-commit-999" {
		t.Fatalf("expected merge_commit_sha persisted in history, got total=%d hist=%+v err=%v", total, hist, err)
	}

	backupPath := filepath.Join(tmp, "snap.db")
	if err := st.Backup(ctx, backupPath); err != nil {
		t.Fatalf("Backup: %v", err)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(backupPath); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("expected backup mode 0600, got %v err=%v", fi.Mode().Perm(), err)
		}
		if fi, err := os.Stat(dbPath); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("expected db mode 0600, got %v err=%v", fi.Mode().Perm(), err)
		}
	}
}

func TestWave2NotificationSecretEncryptionAtRestAndLegacyPlaintextCompat(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := OpenTest(t)

	created, err := st.CreateNotificationChannel(ctx, domain.NotificationChannel{
		Name:      "ops-webhook",
		Kind:      domain.NotifyKindGenericWebhook,
		Enabled:   true,
		TargetURL: "https://hooks.example.com/mr",
		Secret:    "super-secret-hmac-key",
		Events:    []string{domain.NotifyEventPREjected},
	})
	if err != nil {
		t.Fatalf("CreateNotificationChannel: %v", err)
	}
	if created.Secret != "super-secret-hmac-key" || !created.HasSecret {
		t.Fatalf("expected returned channel to carry plaintext secret, got %+v", created)
	}

	// Verify raw SQLite column is encrypted at rest (not plaintext).
	var rawSecret string
	if err := st.DB().QueryRowContext(ctx, `SELECT secret FROM notification_channels WHERE id = ?`, created.ID).Scan(&rawSecret); err != nil {
		t.Fatalf("select raw secret: %v", err)
	}
	if !strings.HasPrefix(rawSecret, store.SecretBoxPrefix) || strings.Contains(rawSecret, "super-secret-hmac-key") {
		t.Fatalf("expected encrypted secret with prefix %q, got %q", store.SecretBoxPrefix, rawSecret)
	}

	// Verify Get and List transparently decrypt.
	got, err := st.GetNotificationChannel(ctx, created.ID)
	if err != nil || got == nil || got.Secret != "super-secret-hmac-key" {
		t.Fatalf("GetNotificationChannel decrypt mismatch: got=%+v err=%v", got, err)
	}

	// Simulate a legacy plaintext row written prior to encryption at rest.
	if _, err := st.DB().ExecContext(ctx, `UPDATE notification_channels SET secret = ? WHERE id = ?`, "legacy-plain-secret", created.ID); err != nil {
		t.Fatalf("inject legacy plaintext: %v", err)
	}
	legacyGot, err := st.GetNotificationChannel(ctx, created.ID)
	if err != nil || legacyGot == nil || legacyGot.Secret != "legacy-plain-secret" {
		t.Fatalf("expected transparent legacy plaintext read, got=%+v err=%v", legacyGot, err)
	}
}

func TestWave2WebhookPayloadScrubAfter24HoursPreservesDLQAndMetadata(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := OpenTest(t)
	now := time.Now().UTC()

	for _, d := range []domain.WebhookDelivery{
		{DeliveryID: "d-old-acc", Event: "pull_request", RepoFullName: "acme/app", Outcome: "accepted", PayloadJSON: `{"big":"old"}`, CreatedAt: now.Add(-48 * time.Hour)},
		{DeliveryID: "d-new-acc", Event: "pull_request", RepoFullName: "acme/app", Outcome: "accepted", PayloadJSON: `{"big":"new"}`, CreatedAt: now.Add(-1 * time.Hour)},
		{DeliveryID: "d-old-dlq", Event: "pull_request", RepoFullName: "acme/app", Outcome: "failed", PayloadJSON: `{"big":"dlq"}`, CreatedAt: now.Add(-48 * time.Hour)},
	} {
		if err := st.AppendWebhookDelivery(ctx, d); err != nil {
			t.Fatalf("AppendWebhookDelivery: %v", err)
		}
	}
	if err := st.PruneWebhookDeliveries(ctx, now.Add(-30*24*time.Hour)); err != nil {
		t.Fatalf("PruneWebhookDeliveries: %v", err)
	}
	items, _, err := st.ListWebhookDeliveries(ctx, domain.WebhookDeliveryFilter{Limit: 10})
	if err != nil || len(items) != 3 {
		t.Fatalf("expected all 3 metadata rows preserved, got %d err=%v", len(items), err)
	}
	byID := map[string]domain.WebhookDelivery{}
	for _, it := range items {
		byID[it.DeliveryID] = it
	}
	if byID["d-old-acc"].PayloadJSON != "" {
		t.Fatalf("expected old accepted payload scrubbed, got %q", byID["d-old-acc"].PayloadJSON)
	}
	if byID["d-new-acc"].PayloadJSON == "" {
		t.Fatalf("expected recent accepted payload retained")
	}
	if byID["d-old-dlq"].PayloadJSON == "" {
		t.Fatalf("expected failed/DLQ payload retained")
	}
}
