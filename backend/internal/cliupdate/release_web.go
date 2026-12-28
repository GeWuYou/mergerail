package cliupdate

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/updater"
)

type atomFeed struct {
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	ID      string     `xml:"id"`
	Title   string     `xml:"title"`
	Updated string     `xml:"updated"`
	Links   []atomLink `xml:"link"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
}

func fetchTargetReleaseFromWeb(ctx context.Context, client *http.Client, opts Options) (githubRelease, error) {
	if opts.Channel == "beta" {
		return fetchBetaReleaseFromAtom(ctx, client, opts)
	}
	return fetchStableReleaseFromWeb(ctx, client, opts)
}

func fetchStableReleaseFromWeb(ctx context.Context, client *http.Client, opts Options) (githubRelease, error) {
	latestURL := fmt.Sprintf("%s/%s/releases/latest", opts.GitHubWebBase, opts.Repo)
	if err := validateDownloadURL(latestURL, opts.AllowInsecureHTTP); err != nil {
		return githubRelease{}, err
	}

	probeClient := buildRedirectCaptureClient(client, opts)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestURL, nil)
	if err != nil {
		return githubRelease{}, err
	}
	req.Header.Set("User-Agent", "mergerail/"+opts.CurrentVersion)

	resp, err := probeClient.Do(req)
	if err != nil {
		return githubRelease{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	tag, err := resolveTagFromLatestResponse(resp, opts.AllowInsecureHTTP)
	if err != nil {
		return githubRelease{}, err
	}
	sv, ok := updater.ParseSemVer(tag)
	if !ok || sv.Prerelease != "" {
		return githubRelease{}, fmt.Errorf("latest release tag %q is not a valid stable SemVer", tag)
	}
	return synthesizeCLIRelease(opts, tag, false, time.Time{}), nil
}

func buildRedirectCaptureClient(base *http.Client, opts Options) *http.Client {
	cloned := *base
	origCheck := base.CheckRedirect
	cloned.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if len(via) > 0 {
			prev := via[len(via)-1]
			if !opts.AllowInsecureHTTP && strings.EqualFold(prev.URL.Scheme, "https") && !strings.EqualFold(req.URL.Scheme, "https") {
				return fmt.Errorf("refusing insecure redirect from %s to %s", prev.URL.Scheme, req.URL.Scheme)
			}
			if !strings.EqualFold(prev.URL.Host, req.URL.Host) {
				req.Header.Del("Authorization")
			}
		}
		if _, ok := extractReleaseTagFromURL(req.URL); ok {
			return http.ErrUseLastResponse
		}
		if origCheck != nil {
			return origCheck(req, via)
		}
		return nil
	}
	return &cloned
}

func resolveTagFromLatestResponse(resp *http.Response, allowInsecure bool) (string, error) {
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		loc := strings.TrimSpace(resp.Header.Get("Location"))
		if loc == "" {
			return "", fmt.Errorf("HTTP %d redirect missing Location header", resp.StatusCode)
		}
		targetURL, err := resp.Request.URL.Parse(loc)
		if err != nil {
			return "", fmt.Errorf("parse redirect Location %q: %w", loc, err)
		}
		if err := validateDownloadURL(targetURL.String(), allowInsecure); err != nil {
			return "", err
		}
		tag, ok := extractReleaseTagFromURL(targetURL)
		if !ok {
			return "", fmt.Errorf("redirect URL %q does not point to a release tag", targetURL.String())
		}
		return tag, nil
	}
	if resp.StatusCode == http.StatusOK && resp.Request != nil && resp.Request.URL != nil {
		if tag, ok := extractReleaseTagFromURL(resp.Request.URL); ok {
			return tag, nil
		}
	}
	return "", fmt.Errorf("unexpected HTTP %d from %s", resp.StatusCode, resp.Request.URL.String())
}

func fetchBetaReleaseFromAtom(ctx context.Context, client *http.Client, opts Options) (githubRelease, error) {
	atomURL := fmt.Sprintf("%s/%s/releases.atom", opts.GitHubWebBase, opts.Repo)
	raw, err := downloadBytesLimited(ctx, client, opts, atomURL, maxReleasesResponseBytes)
	if err != nil {
		return githubRelease{}, err
	}
	var feed atomFeed
	if err := xml.Unmarshal(raw, &feed); err != nil {
		return githubRelease{}, fmt.Errorf("parse releases.atom: %w", err)
	}
	releases := make([]githubRelease, 0, len(feed.Entries))
	for _, entry := range feed.Entries {
		tag, ok := extractAtomEntryTag(entry)
		if !ok {
			continue
		}
		sv, ok := updater.ParseSemVer(tag)
		if !ok {
			continue
		}
		var publishedAt time.Time
		if ts := strings.TrimSpace(entry.Updated); ts != "" {
			if parsed, err := time.Parse(time.RFC3339, ts); err == nil {
				publishedAt = parsed.UTC()
			}
		}
		releases = append(releases, synthesizeCLIRelease(opts, tag, sv.Prerelease != "", publishedAt))
	}
	best, ok := selectBestRelease(releases, opts.Channel)
	if !ok {
		return githubRelease{}, fmt.Errorf("no %s release found in %s releases.atom", opts.Channel, opts.Repo)
	}
	return best, nil
}

func extractAtomEntryTag(entry atomEntry) (string, bool) {
	for _, l := range entry.Links {
		u, err := url.Parse(strings.TrimSpace(l.Href))
		if err != nil {
			continue
		}
		if tag, ok := extractReleaseTagFromURL(u); ok {
			return tag, true
		}
	}
	if idx := strings.LastIndex(strings.TrimSpace(entry.ID), "/"); idx >= 0 {
		candidate := strings.TrimSpace(entry.ID[idx+1:])
		if _, ok := updater.ParseSemVer(candidate); ok {
			return candidate, true
		}
	}
	title := strings.TrimSpace(entry.Title)
	if _, ok := updater.ParseSemVer(title); ok {
		return title, true
	}
	return "", false
}

func extractReleaseTagFromURL(u *url.URL) (string, bool) {
	if u == nil {
		return "", false
	}
	const marker = "/releases/tag/"
	idx := strings.Index(u.Path, marker)
	if idx < 0 {
		return "", false
	}
	rest := strings.Trim(u.Path[idx+len(marker):], "/")
	if rest == "" || strings.Contains(rest, "/") {
		return "", false
	}
	return rest, true
}

func synthesizeCLIRelease(opts Options, tag string, prerelease bool, publishedAt time.Time) githubRelease {
	escapedTag := url.PathEscape(tag)
	dlBase := fmt.Sprintf("%s/%s/releases/download/%s", opts.GitHubWebBase, opts.Repo, escapedTag)
	assetName, _ := expectedCLIArtifact(tag, opts.GOOS, opts.GOARCH)
	return githubRelease{
		TagName:     tag,
		HTMLURL:     fmt.Sprintf("%s/%s/releases/tag/%s", opts.GitHubWebBase, opts.Repo, escapedTag),
		Prerelease:  prerelease,
		PublishedAt: publishedAt,
		Assets: []githubAsset{
			{Name: manifestAssetName, BrowserDownloadURL: dlBase + "/" + manifestAssetName},
			{Name: manifestShaAssetName, BrowserDownloadURL: dlBase + "/" + manifestShaAssetName},
			{Name: checksumsAssetName, BrowserDownloadURL: dlBase + "/" + checksumsAssetName},
			{Name: assetName, BrowserDownloadURL: dlBase + "/" + assetName},
		},
	}
}
