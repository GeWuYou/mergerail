package domain

import (
	"path"
	"sort"
	"strings"
)

// CodeownersEntry represents one parsed pattern -> owners rule from a CODEOWNERS file.
type CodeownersEntry struct {
	Pattern string
	Owners  []string
}

// ParseCodeowners parses a standard GitHub/GitLab/Gitea/Forgejo CODEOWNERS file.
// Blank lines and `#` comments are ignored. Inline `#` comments after owners are stripped.
func ParseCodeowners(raw string) []CodeownersEntry {
	lines := strings.Split(raw, "\n")
	entries := make([]CodeownersEntry, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if idx := strings.Index(trimmed, " #"); idx >= 0 {
			trimmed = strings.TrimSpace(trimmed[:idx])
		}
		fields := strings.Fields(trimmed)
		if len(fields) < 2 {
			continue
		}
		pattern := fields[0]
		owners := make([]string, 0, len(fields)-1)
		for _, tok := range fields[1:] {
			if strings.HasPrefix(tok, "#") {
				break
			}
			owners = append(owners, tok)
		}
		if len(owners) == 0 {
			continue
		}
		entries = append(entries, CodeownersEntry{
			Pattern: pattern,
			Owners:  owners,
		})
	}
	return entries
}

// ResolveCodeowners returns the sorted unique set of CODEOWNERS owners covering changedFiles.
// Following CODEOWNERS precedence, the last matching rule wins for each file.
func ResolveCodeowners(entries []CodeownersEntry, changedFiles []string) []string {
	if len(entries) == 0 || len(changedFiles) == 0 {
		return nil
	}
	ownerSet := make(map[string]string) // lower -> canonical
	for _, rawFile := range changedFiles {
		file := normalizeLanePath(rawFile)
		if file == "" {
			continue
		}
		var matched []string
		for _, entry := range entries {
			if matchCodeownersPattern(entry.Pattern, file) {
				matched = entry.Owners
			}
		}
		for _, owner := range matched {
			key := strings.ToLower(strings.TrimSpace(owner))
			if key == "" {
				continue
			}
			if _, exists := ownerSet[key]; !exists {
				ownerSet[key] = strings.TrimSpace(owner)
			}
		}
	}
	if len(ownerSet) == 0 {
		return nil
	}
	out := make([]string, 0, len(ownerSet))
	for _, v := range ownerSet {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i]) < strings.ToLower(out[j])
	})
	return out
}

// ResolveCodeownersForFile returns the CODEOWNERS owners of the last matching rule for file, or nil if unmatched.
func ResolveCodeownersForFile(entries []CodeownersEntry, rawFile string) []string {
	if len(entries) == 0 {
		return nil
	}
	file := normalizeLanePath(rawFile)
	if file == "" {
		return nil
	}
	var matched []string
	for _, entry := range entries {
		if matchCodeownersPattern(entry.Pattern, file) {
			matched = entry.Owners
		}
	}
	if len(matched) == 0 {
		return nil
	}
	return append([]string(nil), matched...)
}

func matchCodeownersPattern(rawPattern, file string) bool {
	pat := strings.TrimSpace(strings.ReplaceAll(rawPattern, "\\", "/"))
	if pat == "" {
		return false
	}
	if pat == "*" || pat == "**" {
		return true
	}
	if pat == "/*" {
		return !strings.Contains(file, "/")
	}
	anchored := strings.HasPrefix(pat, "/")
	dirOnly := strings.HasSuffix(pat, "/")
	clean := strings.TrimPrefix(pat, "/")
	clean = strings.TrimSuffix(clean, "/")
	if clean == "" {
		return false
	}

	if dirOnly {
		if anchored {
			return strings.HasPrefix(file, clean+"/")
		}
		return strings.HasPrefix(file, clean+"/") || strings.Contains(file, "/"+clean+"/")
	}

	if strings.Contains(clean, "**") {
		if anchored {
			return MatchLanePath(clean, file)
		}
		return MatchLanePath(clean, file) || MatchLanePath("**/"+clean, file)
	}

	if anchored || strings.Contains(clean, "/") {
		return MatchLanePath(clean, file) || strings.HasPrefix(file, clean+"/")
	}
	return matchCodeownersBasename(clean, file)
}

func matchCodeownersBasename(clean, file string) bool {
	if ok, err := path.Match(clean, path.Base(file)); err == nil && ok {
		return true
	}
	for _, seg := range strings.Split(file, "/") {
		if ok, err := path.Match(clean, seg); err == nil && ok {
			return true
		}
	}
	return false
}
