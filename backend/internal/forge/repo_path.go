package forge

import "strings"

// SplitRepoPath splits a repository full path into (owner/namespace, repo).
// Standard two-segment names ("owner/repo") split into ("owner", "repo").
// Nested GitLab subgroup paths ("group/sub/project") split on the last slash
// into ("group/sub", "project") so both owner/repo and nested paths round-trip cleanly.
func SplitRepoPath(fullName string) (owner, repo string, ok bool) {
	trimmed := strings.Trim(strings.TrimSpace(fullName), "/")
	idx := strings.LastIndex(trimmed, "/")
	if idx <= 0 || idx >= len(trimmed)-1 {
		return "", "", false
	}
	owner = strings.TrimSpace(trimmed[:idx])
	repo = strings.TrimSpace(trimmed[idx+1:])
	if owner == "" || repo == "" {
		return "", "", false
	}
	return owner, repo, true
}

// JoinRepoPath joins an owner/namespace and repository name into a canonical full path.
func JoinRepoPath(owner, repo string) string {
	o := strings.Trim(strings.TrimSpace(owner), "/")
	r := strings.Trim(strings.TrimSpace(repo), "/")
	if o == "" {
		return r
	}
	if r == "" {
		return o
	}
	return o + "/" + r
}
