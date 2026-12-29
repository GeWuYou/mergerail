package backupfile

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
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

func TestOffsiteManagerPushPruneRestoreAndCron(t *testing.T) {
	tmp := t.TempDir()
	offsiteDir := filepath.Join(tmp, "offsite")
	targetDB := filepath.Join(tmp, "live.db")

	mgr, err := NewOffsiteManager(OffsiteConfig{
		Enabled:        true,
		Provider:       "local",
		Endpoint:       offsiteDir,
		Prefix:         "cluster-a",
		EncryptionKey:  "backup-master-secret",
		Schedule:       "0 3 * * *",
		RetentionCount: 2,
	}, fakeSQLiteBackupCreator{}, tmp, targetDB, nil)
	if err != nil {
		t.Fatalf("NewOffsiteManager: %v", err)
	}

	ctx := context.Background()
	var lastKey string
	for i := range 3 {
		now := time.Date(2026, 4, 1, 3, i, 0, 0, time.UTC)
		mgr.now = func() time.Time { return now }
		res, err := mgr.Push(ctx)
		if err != nil {
			t.Fatalf("Push #%d: %v", i, err)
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
	if err != nil || !verifyRes.VerifiedOnly || verifyRes.QuickCheck != "ok" {
		t.Fatalf("Restore(verify_only) failed: %+v err=%v", verifyRes, err)
	}

	restoreRes, err := mgr.Restore(ctx, lastKey, false, targetDB)
	if err != nil || restoreRes.RestoredTo != targetDB || restoreRes.QuickCheck != "ok" {
		t.Fatalf("Restore(live) failed: %+v err=%v", restoreRes, err)
	}
	if _, err := os.Stat(targetDB); err != nil {
		t.Fatalf("restored target DB missing: %v", err)
	}

	// Cron expression matching tests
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
