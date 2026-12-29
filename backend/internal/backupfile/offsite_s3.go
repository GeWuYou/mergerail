package backupfile

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
)

// S3Backend implements OffsiteBackend for AWS S3, Cloudflare R2, and S3-compatible object stores
// using pure-stdlib AWS Signature Version 4 (AWS4-HMAC-SHA256) authentication.
type S3Backend struct {
	provider  string
	endpoint  string
	region    string
	bucket    string
	accessKey string
	secretKey string
	client    *http.Client
	now       func() time.Time
}

// Name returns the configured provider identifier ("s3" or "r2").
func (b *S3Backend) Name() string {
	if b.provider != "" {
		return b.provider
	}
	return "s3"
}

// Put uploads an encrypted backup object via SigV4-signed HTTP PUT.
func (b *S3Backend) Put(ctx context.Context, key string, r io.Reader, _ int64) error {
	cleanKey, err := sanitizeOffsiteKey(key)
	if err != nil {
		return err
	}
	payload, err := io.ReadAll(r)
	if err != nil {
		return fmt.Errorf("read upload payload: %w", err)
	}
	targetURL := b.objectURL(cleanKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, targetURL, bytes.NewReader(payload)) //nolint:gosec // G704: operator-configured S3/R2 endpoint
	if err != nil {
		return err
	}
	req.ContentLength = int64(len(payload))
	req.Header.Set("Content-Type", "application/octet-stream")
	b.signRequest(req, payload)

	resp, err := b.client.Do(req) //nolint:gosec // G704: operator-configured S3/R2 endpoint
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("s3 PUT %s failed: HTTP %d: %s", cleanKey, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

// Get downloads an encrypted backup object via SigV4-signed HTTP GET.
func (b *S3Backend) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	cleanKey, err := sanitizeOffsiteKey(key)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.objectURL(cleanKey), nil) //nolint:gosec // G704: operator-configured S3/R2 endpoint
	if err != nil {
		return nil, err
	}
	b.signRequest(req, nil)
	resp, err := b.client.Do(req) //nolint:gosec // G704: operator-configured S3/R2 endpoint
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		_ = resp.Body.Close()
		return nil, fmt.Errorf("s3 GET %s failed: HTTP %d: %s", cleanKey, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return resp.Body, nil
}

type s3ListBucketResult struct {
	Contents []struct {
		Key          string `xml:"Key"`
		LastModified string `xml:"LastModified"`
		ETag         string `xml:"ETag"`
		Size         int64  `xml:"Size"`
	} `xml:"Contents"`
}

// List enumerates objects matching prefix using S3 ListObjectsV2.
func (b *S3Backend) List(ctx context.Context, prefix string) ([]domain.OffsiteBackupObject, error) {
	u, err := url.Parse(b.endpoint + "/" + url.PathEscape(b.bucket))
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("list-type", "2")
	if strings.TrimSpace(prefix) != "" {
		q.Set("prefix", strings.TrimLeft(prefix, "/"))
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil) //nolint:gosec // G704: operator-configured S3/R2 endpoint
	if err != nil {
		return nil, err
	}
	b.signRequest(req, nil)
	resp, err := b.client.Do(req) //nolint:gosec // G704: operator-configured S3/R2 endpoint
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("s3 ListObjectsV2 failed: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed s3ListBucketResult
	if err := xml.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("parse s3 list xml: %w", err)
	}
	out := make([]domain.OffsiteBackupObject, 0, len(parsed.Contents))
	for _, c := range parsed.Contents {
		lm, _ := time.Parse(time.RFC3339Nano, c.LastModified)
		if lm.IsZero() {
			lm, _ = time.Parse(time.RFC3339, c.LastModified)
		}
		out = append(out, domain.OffsiteBackupObject{
			Key:          c.Key,
			SizeBytes:    c.Size,
			LastModified: lm.UTC(),
			ETag:         strings.Trim(c.ETag, `"`),
		})
	}
	sortOffsiteObjectsNewestFirst(out)
	return out, nil
}

// Delete deletes one object key from the S3/R2 bucket.
func (b *S3Backend) Delete(ctx context.Context, key string) error {
	cleanKey, err := sanitizeOffsiteKey(key)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, b.objectURL(cleanKey), nil) //nolint:gosec // G704: operator-configured S3/R2 endpoint
	if err != nil {
		return err
	}
	b.signRequest(req, nil)
	resp, err := b.client.Do(req) //nolint:gosec // G704: operator-configured S3/R2 endpoint
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNotFound && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("s3 DELETE %s failed: HTTP %d: %s", cleanKey, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

func (b *S3Backend) objectURL(key string) string {
	parts := strings.Split(key, "/")
	escaped := make([]string, len(parts))
	for i, p := range parts {
		escaped[i] = url.PathEscape(p)
	}
	return b.endpoint + "/" + url.PathEscape(b.bucket) + "/" + strings.Join(escaped, "/")
}

func (b *S3Backend) signRequest(req *http.Request, payload []byte) {
	nowFn := b.now
	if nowFn == nil {
		nowFn = time.Now
	}
	ts := nowFn().UTC()
	amzDate := ts.Format("20060102T150405Z")
	dateStamp := ts.Format("20060102")

	sum := sha256.Sum256(payload)
	payloadHash := hex.EncodeToString(sum[:])
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)

	if b.accessKey == "" || b.secretKey == "" {
		return
	}

	canonicalURI := req.URL.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalQuery := canonicalizeQuery(req.URL.Query())
	canonicalHeaders := fmt.Sprintf("host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n",
		req.URL.Host, payloadHash, amzDate)
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"

	canonicalReq := strings.Join([]string{
		req.Method,
		canonicalURI,
		canonicalQuery,
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")
	reqHash := sha256.Sum256([]byte(canonicalReq))

	credentialScope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, b.region)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credentialScope,
		hex.EncodeToString(reqHash[:]),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+b.secretKey), dateStamp)
	kRegion := hmacSHA256(kDate, b.region)
	kService := hmacSHA256(kRegion, "s3")
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		b.accessKey, credentialScope, signedHeaders, signature,
	))
}

func canonicalizeQuery(q url.Values) string {
	if len(q) == 0 {
		return ""
	}
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		vals := append([]string(nil), q[k]...)
		sort.Strings(vals)
		for _, v := range vals {
			parts = append(parts, awsURIEncode(k)+"="+awsURIEncode(v))
		}
	}
	return strings.Join(parts, "&")
}

func awsURIEncode(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

func hmacSHA256(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	_, _ = m.Write([]byte(msg))
	return m.Sum(nil)
}

func sortOffsiteObjectsNewestFirst(items []domain.OffsiteBackupObject) {
	sort.Slice(items, func(i, j int) bool {
		if !items[i].LastModified.Equal(items[j].LastModified) {
			return items[i].LastModified.After(items[j].LastModified)
		}
		return items[i].Key > items[j].Key
	})
}
