package webui

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestNewHandlerCachingAndStaticAsset404(t *testing.T) {
	htmlDoc := `<!doctype html><html><head><script>(function(){document.documentElement.dataset.theme="dark";})();</script></head><body><div id="root"></div><script type="module" src="/assets/index-abc123.js"></script></body></html>`
	fsMap := fstest.MapFS{
		"index.html":             {Data: []byte(htmlDoc)},
		"assets/index-abc123.js": {Data: []byte("console.log('ok')")},
		"favicons/dark.svg":      {Data: []byte("<svg/>")},
	}
	h := newHandler(fsMap)

	// 1. Root index.html serves no-cache + strong ETag and honors If-None-Match 304.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("GET / Cache-Control = %q, want no-cache", got)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("GET / missing ETag header")
	}

	rec304 := httptest.NewRecorder()
	req304 := httptest.NewRequest(http.MethodGet, "/queues?tab=history", nil)
	req304.Header.Set("If-None-Match", etag)
	h.ServeHTTP(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("GET /queues with matching ETag status = %d, want 304", rec304.Code)
	}

	// 2. SPA route fallback (including dotted repo slug) serves index.html with no-cache.
	for _, route := range []string{"/queues?tab=history", "/repos/org/foo.bar"} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, route, nil))
		if r.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", route, r.Code)
		}
		if ct := r.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Fatalf("GET %s Content-Type = %q, want text/html", route, ct)
		}
		if cc := r.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Fatalf("GET %s Cache-Control = %q, want no-cache", route, cc)
		}
	}

	// 3. Existing hashed asset gets immutable long-lived cache; favicons get 1-day cache.
	assetRec := httptest.NewRecorder()
	h.ServeHTTP(assetRec, httptest.NewRequest(http.MethodGet, "/assets/index-abc123.js", nil))
	if assetRec.Code != http.StatusOK {
		t.Fatalf("GET existing asset status = %d, want 200", assetRec.Code)
	}
	if cc := assetRec.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Fatalf("GET existing asset Cache-Control = %q, want immutable", cc)
	}

	favRec := httptest.NewRecorder()
	h.ServeHTTP(favRec, httptest.NewRequest(http.MethodGet, "/favicons/dark.svg", nil))
	if favRec.Code != http.StatusOK || favRec.Header().Get("Cache-Control") != "public, max-age=86400" {
		t.Fatalf("GET favicon status=%d cc=%q", favRec.Code, favRec.Header().Get("Cache-Control"))
	}

	// 4. Missing static assets MUST return 404 with no-store (never 200 text/html).
	for _, missing := range []string{"/assets/QueuesPage-oldhash.js", "/assets/style-old.css", "/favicons/missing.svg", "/missing.js", "/assets"} {
		mr := httptest.NewRecorder()
		h.ServeHTTP(mr, httptest.NewRequest(http.MethodGet, missing, nil))
		if mr.Code != http.StatusNotFound {
			t.Fatalf("GET %s status = %d, want 404 (body=%q)", missing, mr.Code, mr.Body.String())
		}
		if cc := mr.Header().Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("GET %s Cache-Control = %q, want no-store", missing, cc)
		}
	}
}

func TestExtractInlineScriptCSPHashes(t *testing.T) {
	inlineBody := `(function(){document.documentElement.dataset.theme="dark";})();`
	htmlDoc := `<!doctype html><html><head><script>` + inlineBody + `</script><script type="module" src="/assets/index.js"></script><script>` + inlineBody + `</script></head><body></body></html>`

	hashes := extractInlineScriptCSPHashes([]byte(htmlDoc))
	sum := sha256.Sum256([]byte(inlineBody))
	want := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	if len(hashes) != 1 || hashes[0] != want {
		t.Fatalf("extractInlineScriptCSPHashes() = %v, want [%s]", hashes, want)
	}

	if none := extractInlineScriptCSPHashes([]byte(`<html><script type="module" src="/src/main.tsx"></script></html>`)); len(none) != 0 {
		t.Fatalf("expected no hashes for external-only script, got %v", none)
	}
}
