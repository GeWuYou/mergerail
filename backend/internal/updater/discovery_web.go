package updater

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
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

func (s *Service) fetchGitHubReleasesFromWeb(ctx context.Context, channel string) ([]githubRelease, error) {
	if channel == "beta" {
		return s.fetchReleasesFromAtom(ctx)
	}
	rel, err := s.fetchLatestStableReleaseFromWeb(ctx)
	if err != nil {
		return nil, err
	}
	return []githubRelease{rel}, nil
}

func (s *Service) fetchLatestStableReleaseFromWeb(ctx context.Context) (githubRelease, error) {
	latestURL := fmt.Sprintf("%s/%s/releases/latest", s.opts.GitHubWebBase, s.opts.Repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestURL, nil)
	if err != nil {
		return githubRelease{}, err
	}
	req.Header.Set("User-Agent", "mergerail/"+s.opts.Build.Version)

	probeClient := s.redirectCaptureClient()
	resp, err := probeClient.Do(req)
	if err != nil {
		return githubRelease{}, fmt.Errorf("fetch github latest release web redirect: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	tag, err := resolveWebLatestTag(resp)
	if err != nil {
		return githubRelease{}, err
	}
	sv, ok := ParseSemVer(tag)
	if !ok || sv.Prerelease != "" {
		return githubRelease{}, fmt.Errorf("latest release tag %q is not a valid stable SemVer", tag)
	}
	return s.synthesizeWebRelease(tag, false, time.Time{}), nil
}

func (s *Service) redirectCaptureClient() *http.Client {
	base := s.safeHTTPClient()
	cloned := *base
	origCheck := base.CheckRedirect
	cloned.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if len(via) > 0 {
			prev := via[len(via)-1]
			if strings.EqualFold(prev.URL.Scheme, "https") && !strings.EqualFold(req.URL.Scheme, "https") {
				return fmt.Errorf("refusing insecure redirect from %s to %s", prev.URL.Scheme, req.URL.Scheme)
			}
			if !strings.EqualFold(prev.URL.Host, req.URL.Host) {
				req.Header.Del("Authorization")
			}
		}
		if _, ok := extractWebReleaseTag(req.URL); ok {
			return http.ErrUseLastResponse
		}
		if origCheck != nil {
			return origCheck(req, via)
		}
		return nil
	}
	return &cloned
}

func resolveWebLatestTag(resp *http.Response) (string, error) {
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		loc := strings.TrimSpace(resp.Header.Get("Location"))
		if loc == "" {
			return "", fmt.Errorf("HTTP %d redirect missing Location header", resp.StatusCode)
		}
		targetURL, err := resp.Request.URL.Parse(loc)
		if err != nil {
			return "", fmt.Errorf("parse redirect Location %q: %w", loc, err)
		}
		tag, ok := extractWebReleaseTag(targetURL)
		if !ok {
			return "", fmt.Errorf("redirect URL %q does not point to a release tag", targetURL.String())
		}
		return tag, nil
	}
	if resp.StatusCode == http.StatusOK && resp.Request != nil && resp.Request.URL != nil {
		if tag, ok := extractWebReleaseTag(resp.Request.URL); ok {
			return tag, nil
		}
	}
	return "", fmt.Errorf("unexpected HTTP %d from %s", resp.StatusCode, resp.Request.URL.String())
}

func (s *Service) fetchReleasesFromAtom(ctx context.Context) ([]githubRelease, error) {
	atomURL := fmt.Sprintf("%s/%s/releases.atom", s.opts.GitHubWebBase, s.opts.Repo)
	raw, err := s.downloadLimited(ctx, atomURL, maxReleasesResponseSize)
	if err != nil {
		return nil, fmt.Errorf("fetch github releases.atom: %w", err)
	}
	var feed atomFeed
	if err := xml.Unmarshal(raw, &feed); err != nil {
		return nil, fmt.Errorf("parse github releases.atom: %w", err)
	}
	releases := make([]githubRelease, 0, len(feed.Entries))
	for _, entry := range feed.Entries {
		tag, ok := extractAtomEntryTag(entry)
		if !ok {
			continue
		}
		sv, ok := ParseSemVer(tag)
		if !ok {
			continue
		}
		var publishedAt time.Time
		if ts := strings.TrimSpace(entry.Updated); ts != "" {
			if parsed, parseErr := time.Parse(time.RFC3339, ts); parseErr == nil {
				publishedAt = parsed.UTC()
			}
		}
		releases = append(releases, s.synthesizeWebRelease(tag, sv.Prerelease != "", publishedAt))
	}
	if len(releases) == 0 {
		return nil, fmt.Errorf("no valid SemVer releases found in %s releases.atom", s.opts.Repo)
	}
	return releases, nil
}

func extractAtomEntryTag(entry atomEntry) (string, bool) {
	for _, l := range entry.Links {
		u, err := url.Parse(strings.TrimSpace(l.Href))
		if err != nil {
			continue
		}
		if tag, ok := extractWebReleaseTag(u); ok {
			return tag, true
		}
	}
	if idx := strings.LastIndex(strings.TrimSpace(entry.ID), "/"); idx >= 0 {
		candidate := strings.TrimSpace(entry.ID[idx+1:])
		if _, ok := ParseSemVer(candidate); ok {
			return candidate, true
		}
	}
	title := strings.TrimSpace(entry.Title)
	if _, ok := ParseSemVer(title); ok {
		return title, true
	}
	return "", false
}

func extractWebReleaseTag(u *url.URL) (string, bool) {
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

func (s *Service) synthesizeWebRelease(tag string, prerelease bool, publishedAt time.Time) githubRelease {
	escapedTag := url.PathEscape(tag)
	dlBase := fmt.Sprintf("%s/%s/releases/download/%s", s.opts.GitHubWebBase, s.opts.Repo, escapedTag)
	return githubRelease{
		TagName:     tag,
		HTMLURL:     fmt.Sprintf("%s/%s/releases/tag/%s", s.opts.GitHubWebBase, s.opts.Repo, escapedTag),
		Prerelease:  prerelease,
		PublishedAt: publishedAt,
		Assets: []githubAsset{
			{Name: manifestAssetName, BrowserDownloadURL: dlBase + "/" + manifestAssetName},
			{Name: manifestShaAssetName, BrowserDownloadURL: dlBase + "/" + manifestShaAssetName},
		},
	}
}
