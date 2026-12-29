package backupfile

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
)

// WebDAVBackend implements OffsiteBackend via standard WebDAV PUT / GET / PROPFIND / DELETE.
type WebDAVBackend struct {
	endpoint string
	username string
	password string
	client   *http.Client
}

// Name returns "webdav".
func (b *WebDAVBackend) Name() string { return "webdav" }

// Put uploads an encrypted backup file to WebDAV using HTTP PUT.
func (b *WebDAVBackend) Put(ctx context.Context, key string, r io.Reader, size int64) error {
	cleanKey, err := sanitizeOffsiteKey(key)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, b.targetURL(cleanKey), r) //nolint:gosec // G704: operator-configured WebDAV endpoint
	if err != nil {
		return err
	}
	if size >= 0 {
		req.ContentLength = size
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	b.applyAuth(req)
	resp, err := b.client.Do(req) //nolint:gosec // G704: operator-configured WebDAV endpoint
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("webdav PUT %s failed: HTTP %d: %s", cleanKey, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

// Get downloads an encrypted backup object from WebDAV via HTTP GET.
func (b *WebDAVBackend) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	cleanKey, err := sanitizeOffsiteKey(key)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.targetURL(cleanKey), nil) //nolint:gosec // G704: operator-configured WebDAV endpoint
	if err != nil {
		return nil, err
	}
	b.applyAuth(req)
	resp, err := b.client.Do(req) //nolint:gosec // G704: operator-configured WebDAV endpoint
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		_ = resp.Body.Close()
		return nil, fmt.Errorf("webdav GET %s failed: HTTP %d: %s", cleanKey, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return resp.Body, nil
}

type davMultistatus struct {
	Responses []struct {
		Href     string `xml:"href"`
		Propstat []struct {
			Prop struct {
				ContentLength int64  `xml:"getcontentlength"`
				LastModified  string `xml:"getlastmodified"`
				ETag          string `xml:"getetag"`
				ResourceType  struct {
					Collection *struct{} `xml:"collection"`
				} `xml:"resourcetype"`
			} `xml:"prop"`
		} `xml:"propstat"`
	} `xml:"response"`
}

// List enumerates backup files via WebDAV PROPFIND (Depth: 1).
func (b *WebDAVBackend) List(ctx context.Context, prefix string) ([]domain.OffsiteBackupObject, error) {
	cleanPrefix := strings.Trim(strings.ReplaceAll(strings.TrimSpace(prefix), "\\", "/"), "/")
	target := b.endpoint + "/"
	if cleanPrefix != "" {
		target = b.targetURL(cleanPrefix) + "/"
	}
	propBody := `<?xml version="1.0" encoding="utf-8"?><d:propfind xmlns:d="DAV:"><d:prop><d:getcontentlength/><d:getlastmodified/><d:getetag/><d:resourcetype/></d:prop></d:propfind>`
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", target, bytes.NewBufferString(propBody)) //nolint:gosec // G704: operator-configured WebDAV endpoint
	if err != nil {
		return nil, err
	}
	req.Header.Set("Depth", "1")
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")
	b.applyAuth(req)

	resp, err := b.client.Do(req) //nolint:gosec // G704: operator-configured WebDAV endpoint
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return []domain.OffsiteBackupObject{}, nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("webdav PROPFIND failed: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var ms davMultistatus
	if err := xml.Unmarshal(raw, &ms); err != nil {
		return nil, fmt.Errorf("parse webdav PROPFIND xml: %w", err)
	}
	baseURL, _ := url.Parse(b.endpoint)
	basePath := "/"
	if baseURL != nil && baseURL.Path != "" {
		basePath = strings.TrimRight(baseURL.Path, "/") + "/"
	}

	out := make([]domain.OffsiteBackupObject, 0, len(ms.Responses))
	for _, r := range ms.Responses {
		if len(r.Propstat) == 0 {
			continue
		}
		prop := r.Propstat[0].Prop
		if prop.ResourceType.Collection != nil || strings.HasSuffix(r.Href, "/") {
			continue
		}
		key := extractDAVKey(r.Href, basePath, cleanPrefix)
		if key == "" {
			continue
		}
		lm, _ := http.ParseTime(prop.LastModified)
		if lm.IsZero() {
			lm, _ = time.Parse(time.RFC3339, prop.LastModified)
		}
		out = append(out, domain.OffsiteBackupObject{
			Key:          key,
			SizeBytes:    prop.ContentLength,
			LastModified: lm.UTC(),
			ETag:         strings.Trim(prop.ETag, `"`),
		})
	}
	sortOffsiteObjectsNewestFirst(out)
	return out, nil
}

// Delete removes one backup object via WebDAV DELETE.
func (b *WebDAVBackend) Delete(ctx context.Context, key string) error {
	cleanKey, err := sanitizeOffsiteKey(key)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, b.targetURL(cleanKey), nil) //nolint:gosec // G704: operator-configured WebDAV endpoint
	if err != nil {
		return err
	}
	b.applyAuth(req)
	resp, err := b.client.Do(req) //nolint:gosec // G704: operator-configured WebDAV endpoint
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNotFound && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("webdav DELETE %s failed: HTTP %d: %s", cleanKey, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

func (b *WebDAVBackend) targetURL(key string) string {
	parts := strings.Split(strings.TrimLeft(key, "/"), "/")
	escaped := make([]string, len(parts))
	for i, p := range parts {
		escaped[i] = url.PathEscape(p)
	}
	return b.endpoint + "/" + strings.Join(escaped, "/")
}

func (b *WebDAVBackend) applyAuth(req *http.Request) {
	if b.username != "" {
		req.SetBasicAuth(b.username, b.password)
	} else if b.password != "" {
		req.Header.Set("Authorization", "Bearer "+b.password)
	}
}

func extractDAVKey(href, basePath, prefix string) string {
	u, err := url.Parse(href)
	p := href
	if err == nil && u.Path != "" {
		p = u.Path
	}
	if unesc, err := url.PathUnescape(p); err == nil {
		p = unesc
	}
	p = strings.TrimPrefix(p, basePath)
	p = strings.TrimLeft(p, "/")
	if p == "" || p == prefix {
		return ""
	}
	if prefix != "" && !strings.HasPrefix(p, prefix+"/") {
		return path.Join(prefix, path.Base(p))
	}
	return p
}
