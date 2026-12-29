package backupfile

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
)

func TestEnvelopeEncryptDecryptAndTamperDetection(t *testing.T) {
	plain := []byte("sensitive sqlite snapshot payload bytes 1234567890")
	enc, err := EncryptBytes(plain, "super-secret-passphrase", EnvelopeMeta{Filename: "test.db"})
	if err != nil {
		t.Fatalf("EncryptBytes: %v", err)
	}
	if bytes.Contains(enc, plain) {
		t.Fatal("ciphertext must not contain plaintext")
	}

	got, meta, err := DecryptBytes(enc, "super-secret-passphrase")
	if err != nil {
		t.Fatalf("DecryptBytes: %v", err)
	}
	if !bytes.Equal(got, plain) || meta.Filename != "test.db" || meta.PlaintextSize != int64(len(plain)) {
		t.Fatalf("decrypted mismatch: len=%d meta=%+v", len(got), meta)
	}

	// Wrong passphrase must fail.
	if _, _, err := DecryptBytes(enc, "wrong-key"); err == nil {
		t.Fatal("expected error with wrong encryption key")
	}

	// Tampered ciphertext must fail GCM authentication.
	tampered := append([]byte(nil), enc...)
	tampered[len(tampered)-1] ^= 0xFF
	if _, _, err := DecryptBytes(tampered, "super-secret-passphrase"); err == nil {
		t.Fatal("expected GCM auth failure on tampered envelope")
	}
}

func TestS3OffsiteBackend(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{}

	s3Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		serveMockS3(w, r, objects)
	}))
	defer s3Srv.Close()

	s3Backend, err := NewOffsiteBackend(OffsiteConfig{
		Provider:  "r2",
		Endpoint:  s3Srv.URL,
		Bucket:    "test-bucket",
		AccessKey: "AKIAEXAMPLE",
		SecretKey: "SECRETEXAMPLE",
	})
	if err != nil {
		t.Fatalf("NewOffsiteBackend(r2): %v", err)
	}
	ctx := context.Background()
	if err := s3Backend.Put(ctx, "backups/a.enc", bytes.NewReader([]byte("hello-s3")), 8); err != nil {
		t.Fatalf("s3 Put: %v", err)
	}
	listed, err := s3Backend.List(ctx, "backups/")
	if err != nil || len(listed) != 1 || listed[0].Key != "backups/a.enc" {
		t.Fatalf("s3 List unexpected: %+v err=%v", listed, err)
	}
	rc, err := s3Backend.Get(ctx, "backups/a.enc")
	if err != nil {
		t.Fatalf("s3 Get: %v", err)
	}
	gotBytes, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(gotBytes) != "hello-s3" {
		t.Fatalf("s3 Get body=%q", string(gotBytes))
	}
	if err := s3Backend.Delete(ctx, "backups/a.enc"); err != nil {
		t.Fatalf("s3 Delete: %v", err)
	}
}

func serveMockS3(w http.ResponseWriter, r *http.Request, objects map[string][]byte) {
	switch r.Method {
	case http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		objects[strings.TrimPrefix(r.URL.Path, "/test-bucket/")] = body
		w.WriteHeader(http.StatusOK)
	case http.MethodGet:
		if r.URL.Query().Get("list-type") == "2" {
			var b strings.Builder
			b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><ListBucketResult>`)
			for k, v := range objects {
				fmt.Fprintf(&b, `<Contents><Key>%s</Key><LastModified>2026-04-01T12:00:00Z</LastModified><ETag>"abc"</ETag><Size>%d</Size></Contents>`, k, len(v))
			}
			b.WriteString(`</ListBucketResult>`)
			_, _ = w.Write([]byte(b.String()))
			return
		}
		data, ok := objects[strings.TrimPrefix(r.URL.Path, "/test-bucket/")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(data)
	case http.MethodDelete:
		delete(objects, strings.TrimPrefix(r.URL.Path, "/test-bucket/"))
		w.WriteHeader(http.StatusNoContent)
	}
}

func TestWebDAVOffsiteBackend(t *testing.T) {
	davObjects := map[string][]byte{}
	davSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "davuser" || pass != "davpass" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		serveMockWebDAV(w, r, davObjects)
	}))
	defer davSrv.Close()

	davBackend, err := NewOffsiteBackend(OffsiteConfig{
		Provider:  "webdav",
		Endpoint:  davSrv.URL + "/dav",
		AccessKey: "davuser",
		SecretKey: "davpass",
	})
	if err != nil {
		t.Fatalf("NewOffsiteBackend(webdav): %v", err)
	}
	ctx := context.Background()
	if err := davBackend.Put(ctx, "prefix/b.enc", bytes.NewReader([]byte("hello-dav")), 9); err != nil {
		t.Fatalf("webdav Put: %v", err)
	}
	davList, err := davBackend.List(ctx, "prefix")
	if err != nil || len(davList) != 1 {
		t.Fatalf("webdav List unexpected: %+v err=%v", davList, err)
	}
}

func serveMockWebDAV(w http.ResponseWriter, r *http.Request, davObjects map[string][]byte) {
	key := strings.TrimPrefix(r.URL.Path, "/dav/")
	switch r.Method {
	case http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		davObjects[key] = body
		w.WriteHeader(http.StatusCreated)
	case "PROPFIND":
		var b strings.Builder
		b.WriteString(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:">`)
		for k, v := range davObjects {
			fmt.Fprintf(&b, `<d:response><d:href>/dav/%s</d:href><d:propstat><d:prop><d:getcontentlength>%d</d:getcontentlength><d:getlastmodified>Wed, 01 Apr 2026 12:00:00 GMT</d:getlastmodified><d:resourcetype/></d:prop></d:propstat></d:response>`, k, len(v))
		}
		b.WriteString(`</d:multistatus>`)
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(b.String()))
	case http.MethodGet:
		_, _ = w.Write(davObjects[key])
	case http.MethodDelete:
		delete(davObjects, key)
		w.WriteHeader(http.StatusNoContent)
	}
}

type fakeSQLiteBackupCreator struct{}

func (fakeSQLiteBackupCreator) Backup(ctx context.Context, destPath string) error {
	db, err := sql.Open("sqlite", destPath)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	_, err = db.ExecContext(ctx, `CREATE TABLE sample (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO sample (id, name) VALUES (1, 'ok');`)
	return err
}

func newTestOffsiteManager(t *testing.T) (*OffsiteManager, string) {
	t.Helper()
	tmp := t.TempDir()
	targetDB := filepath.Join(tmp, "live.db")
	mgr, err := NewOffsiteManager(OffsiteConfig{
		Enabled:        true,
		Provider:       "local",
		Endpoint:       filepath.Join(tmp, "offsite"),
		Prefix:         "cluster-a",
		EncryptionKey:  "backup-master-secret",
		Schedule:       "0 3 * * *",
		RetentionCount: 2,
	}, fakeSQLiteBackupCreator{}, tmp, targetDB, nil)
	if err != nil {
		t.Fatalf("NewOffsiteManager: %v", err)
	}
	return mgr, targetDB
}

func TestOffsiteManagerPushPruneAndCron(t *testing.T) {
	mgr, _ := newTestOffsiteManager(t)
	ctx := context.Background()
	var lastKey string
	for i := range 3 {
		now := time.Date(2026, 4, 1, 3, i, 0, 0, time.UTC)
		mgr.now = func() time.Time { return now }
		res, err := mgr.Push(ctx)
		if err != nil {
			t.Fatalf("Push #%d: %v", i, err)
		}
		if len(res.SHA256Digest) != 64 {
			t.Fatalf("expected 64-char hex SHA256Digest populated, got %q", res.SHA256Digest)
		}
		lastKey = res.Key
	}

	objs, err := mgr.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(objs) != 2 {
		t.Fatalf("expected retention pruning to keep 2 archives, got %d", len(objs))
	}
	verifyRes, err := mgr.Restore(ctx, lastKey, true, "")
	if err != nil || !verifyRes.VerifiedOnly || verifyRes.QuickCheck != "ok" || verifyRes.RestoredTo != "" {
		t.Fatalf("Restore(verify_only) failed: %+v err=%v", verifyRes, err)
	}

	if !MatchCronExpression("0 3 * * *", time.Date(2026, 4, 1, 3, 0, 0, 0, time.UTC)) {
		t.Fatal("expected 0 3 * * * to match 03:00 UTC")
	}
	if MatchCronExpression("0 3 * * *", time.Date(2026, 4, 1, 4, 0, 0, 0, time.UTC)) {
		t.Fatal("did not expect 0 3 * * * to match 04:00 UTC")
	}
	if !MatchCronExpression("*/15 * * * *", time.Date(2026, 4, 1, 4, 45, 0, 0, time.UTC)) {
		t.Fatal("expected */15 * * * * to match minute 45")
	}
}

func assertLiveDBSidecars(t *testing.T, targetDB string) {
	t.Helper()
	for suffix, want := range map[string]string{"": "live-db-sentinel", "-wal": "live-wal-sentinel", "-shm": "live-shm-sentinel"} {
		if got, err := os.ReadFile(targetDB + suffix); err != nil || string(got) != want {
			t.Fatalf("live file %s was modified: %q err=%v", targetDB+suffix, string(got), err)
		}
	}
}

func assertStagedRestoreValid(t *testing.T, restoreRes OffsiteRestoreResult, wantRestoreDir, wantStagedPath string) {
	t.Helper()
	if restoreRes.RestoredTo != wantStagedPath {
		t.Fatalf("expected staged path %q, got %q", wantStagedPath, restoreRes.RestoredTo)
	}
	if err := VerifyQuickCheck(context.Background(), wantStagedPath); err != nil {
		t.Fatalf("staged restored DB failed quick_check: %v", err)
	}
	if runtime.GOOS != "windows" {
		if dirInfo, err := os.Stat(wantRestoreDir); err != nil || dirInfo.Mode().Perm() != 0o700 {
			t.Fatalf("expected restored/ dir perms 0700, got info=%v err=%v", dirInfo, err)
		}
	}
}

func TestOffsiteManagerRestoreStagingAndGuards(t *testing.T) {
	mgr, targetDB := newTestOffsiteManager(t)
	ctx := context.Background()
	mgr.now = func() time.Time { return time.Date(2026, 4, 1, 3, 0, 0, 0, time.UTC) }
	pushed, err := mgr.Push(ctx)
	if err != nil {
		t.Fatalf("Push: %v", err)
	}
	lastKey := pushed.Key

	// Out-of-prefix keys must be rejected with ErrInvalidPolicy.
	if _, err := mgr.Restore(ctx, "cluster-b/other.mrbackup.enc", true, ""); !errors.Is(err, domain.ErrInvalidPolicy) {
		t.Fatalf("expected ErrInvalidPolicy for out-of-prefix key, got %v", err)
	}

	// Seed a live targetDB + -wal/-shm sidecars and prove Restore NEVER overwrites or unlinks them.
	for suffix, content := range map[string]string{"": "live-db-sentinel", "-wal": "live-wal-sentinel", "-shm": "live-shm-sentinel"} {
		if err := os.WriteFile(targetDB+suffix, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// Arbitrary absolute path and traversal target_path must be rejected.
	for _, badTarget := range []string{targetDB, "../escape.db", "sub/dir.db", "/tmp/evil.db", `a\b.db`, "..", "."} {
		if _, err := mgr.Restore(ctx, lastKey, false, badTarget); !errors.Is(err, domain.ErrInvalidPolicy) {
			t.Fatalf("expected ErrInvalidPolicy for target_path=%q, got %v", badTarget, err)
		}
	}

	// Bare filename stages cleanly inside <dir(targetDB)>/restored/ with 0700 dir perms without touching live DB.
	restoreRes, err := mgr.Restore(ctx, lastKey, false, "recovered.db")
	if err != nil || restoreRes.QuickCheck != "ok" {
		t.Fatalf("Restore(staged bare filename) failed: %+v err=%v", restoreRes, err)
	}
	wantRestoreDir := filepath.Join(filepath.Dir(targetDB), "restored")
	assertStagedRestoreValid(t, restoreRes, wantRestoreDir, filepath.Join(wantRestoreDir, "recovered.db"))

	// Empty target_path also stages under restored/ with generated filename.
	autoRes, err := mgr.Restore(ctx, lastKey, false, "")
	if err != nil || !strings.HasPrefix(autoRes.RestoredTo, wantRestoreDir+string(filepath.Separator)) {
		t.Fatalf("expected auto-staged restore under %q, got %+v err=%v", wantRestoreDir, autoRes, err)
	}
	assertLiveDBSidecars(t, targetDB)
}
