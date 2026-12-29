// Package webui serves the embedded React single-page application.
package webui

import (
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var distFS embed.FS

var staticAssetExtensions = map[string]struct{}{
	".js":          {},
	".mjs":         {},
	".cjs":         {},
	".css":         {},
	".map":         {},
	".wasm":        {},
	".svg":         {},
	".png":         {},
	".jpg":         {},
	".jpeg":        {},
	".gif":         {},
	".webp":        {},
	".avif":        {},
	".ico":         {},
	".woff":        {},
	".woff2":       {},
	".ttf":         {},
	".otf":         {},
	".json":        {},
	".txt":         {},
	".xml":         {},
	".webmanifest": {},
}

// NewHandler returns an http.Handler serving the embedded React SPA with index.html fallback.
func NewHandler() http.Handler {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return http.NotFoundHandler()
	}
	return newHandler(sub)
}

func newHandler(sub fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(sub))
	indexRaw, indexErr := fs.ReadFile(sub, "index.html")
	var indexETag string
	if indexErr == nil {
		sum := sha256.Sum256(indexRaw)
		indexETag = fmt.Sprintf(`"%x"`, sum[:16])
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if clean == "" {
			clean = "index.html"
		}
		if clean == "index.html" {
			serveIndexHTML(w, r, indexRaw, indexErr, indexETag)
			return
		}
		if f, err := sub.Open(clean); err == nil {
			stat, statErr := f.Stat()
			_ = f.Close()
			if statErr == nil && !stat.IsDir() {
				switch {
				case strings.HasPrefix(clean, "assets/"):
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				case strings.HasPrefix(clean, "favicons/"):
					w.Header().Set("Cache-Control", "public, max-age=86400")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		// Never serve index.html (200 text/html) for missing static assets or hashed chunks.
		if isStaticAssetPath(clean) {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}
		serveIndexHTML(w, r, indexRaw, indexErr, indexETag)
	})
}

func serveIndexHTML(w http.ResponseWriter, r *http.Request, raw []byte, readErr error, etag string) {
	if readErr != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if etag != "" {
		w.Header().Set("ETag", etag)
		if etagMatches(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(raw)
}

func etagMatches(headerValue, etag string) bool {
	if headerValue == "" || etag == "" {
		return false
	}
	for _, part := range strings.Split(headerValue, ",") {
		candidate := strings.TrimSpace(part)
		if candidate == "*" || candidate == etag || strings.TrimPrefix(candidate, "W/") == etag {
			return true
		}
	}
	return false
}

func isStaticAssetPath(clean string) bool {
	if clean == "assets" || strings.HasPrefix(clean, "assets/") ||
		clean == "favicons" || strings.HasPrefix(clean, "favicons/") {
		return true
	}
	ext := strings.ToLower(path.Ext(clean))
	if ext == "" {
		return false
	}
	_, ok := staticAssetExtensions[ext]
	return ok
}

// InlineScriptCSPHashes returns deduplicated CSP `'sha256-...'` tokens for inline `<script>`
// elements present in the embedded `dist/index.html` (such as the zero-FOUC appearance bootstrap).
func InlineScriptCSPHashes() []string {
	raw, err := fs.ReadFile(distFS, "dist/index.html")
	if err != nil {
		return nil
	}
	return extractInlineScriptCSPHashes(raw)
}

func extractInlineScriptCSPHashes(htmlBytes []byte) []string {
	src := string(htmlBytes)
	lower := strings.ToLower(src)
	var hashes []string
	seen := make(map[string]struct{})
	pos := 0

	for pos < len(lower) {
		idx := strings.Index(lower[pos:], "<script")
		if idx < 0 {
			break
		}
		openStart := pos + idx
		afterTag := openStart + len("<script")
		if afterTag < len(lower) {
			ch := lower[afterTag]
			if ch != '>' && ch != ' ' && ch != '\t' && ch != '\n' && ch != '\r' && ch != '/' {
				pos = afterTag
				continue
			}
		}
		openEndRel := strings.IndexByte(lower[afterTag:], '>')
		if openEndRel < 0 {
			break
		}
		openEnd := afterTag + openEndRel
		attrs := lower[afterTag:openEnd]
		closeRel := strings.Index(lower[openEnd+1:], "</script>")
		if closeRel < 0 {
			break
		}
		bodyStart := openEnd + 1
		bodyEnd := bodyStart + closeRel
		pos = bodyEnd + len("</script>")

		if hasSrcAttribute(attrs) {
			continue
		}
		body := src[bodyStart:bodyEnd]
		if body == "" {
			continue
		}
		sum := sha256.Sum256([]byte(body))
		token := fmt.Sprintf("'sha256-%s'", base64.StdEncoding.EncodeToString(sum[:]))
		if _, dup := seen[token]; dup {
			continue
		}
		seen[token] = struct{}{}
		hashes = append(hashes, token)
	}
	return hashes
}

func isHTMLSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func skipAttrValue(attrs string, i int) int {
	for i < len(attrs) && isHTMLSpace(attrs[i]) {
		i++
	}
	if i >= len(attrs) {
		return i
	}
	if attrs[i] == '"' || attrs[i] == '\'' {
		quote := attrs[i]
		i++
		if end := strings.IndexByte(attrs[i:], quote); end >= 0 {
			return i + end + 1
		}
		return len(attrs)
	}
	for i < len(attrs) && !isHTMLSpace(attrs[i]) {
		i++
	}
	return i
}

func hasSrcAttribute(attrs string) bool {
	for i := 0; i < len(attrs); {
		for i < len(attrs) && (isHTMLSpace(attrs[i]) || attrs[i] == '/') {
			i++
		}
		nameStart := i
		for i < len(attrs) && attrs[i] != '=' && !isHTMLSpace(attrs[i]) && attrs[i] != '/' {
			i++
		}
		name := attrs[nameStart:i]
		for i < len(attrs) && isHTMLSpace(attrs[i]) {
			i++
		}
		if i < len(attrs) && attrs[i] == '=' {
			if name == "src" {
				return true
			}
			i = skipAttrValue(attrs, i+1)
		}
	}
	return false
}
