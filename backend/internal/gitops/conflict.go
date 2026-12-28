package gitops

import (
	"fmt"
	"strings"
)

const maxRawConflictReasonLen = 4000

type mergeFailure struct {
	reason        string
	conflictFiles []string
	rawReason     string
}

func newMergeFailure(out string, err error) mergeFailure {
	return mergeFailure{
		reason:        summarizeGitConflict(out, err),
		conflictFiles: extractConflictFiles(out),
		rawReason:     rawConflictReason(out, err),
	}
}

// extractConflictFiles parses Git merge conflict output lines and returns deduplicated
// relative file paths in stable first-seen order.
func extractConflictFiles(out string) []string {
	if strings.TrimSpace(out) == "" {
		return nil
	}
	seen := make(map[string]struct{})
	var files []string
	for _, rawLine := range strings.Split(out, "\n") {
		ln := strings.TrimSpace(rawLine)
		if !strings.HasPrefix(ln, "CONFLICT") {
			continue
		}
		path := parseConflictLinePath(ln)
		if path == "" {
			continue
		}
		if _, exists := seen[path]; exists {
			continue
		}
		seen[path] = struct{}{}
		files = append(files, path)
	}
	return files
}

func parseConflictLinePath(line string) string {
	idx := strings.Index(line, ":")
	if idx < 0 {
		return ""
	}
	rest := strings.TrimSpace(line[idx+1:])
	if rest == "" {
		return ""
	}
	if p := extractPrefixedConflictPath(rest); p != "" {
		return p
	}
	return extractMarkerConflictPath(rest)
}

func extractPrefixedConflictPath(rest string) string {
	switch {
	case strings.HasPrefix(rest, "Merge conflict in "):
		return cleanConflictPath(strings.TrimPrefix(rest, "Merge conflict in "))
	case strings.HasPrefix(rest, "Cannot merge binary files: "):
		p := strings.TrimPrefix(rest, "Cannot merge binary files: ")
		if paren := strings.Index(p, " ("); paren >= 0 {
			p = p[:paren]
		}
		return cleanConflictPath(p)
	case strings.HasPrefix(rest, "directory in the way of "):
		p := strings.TrimPrefix(rest, "directory in the way of ")
		if fromIdx := strings.Index(p, " from "); fromIdx >= 0 {
			p = p[:fromIdx]
		}
		return cleanConflictPath(p)
	case strings.HasPrefix(rest, "There is a directory with name "):
		p := strings.TrimPrefix(rest, "There is a directory with name ")
		if inIdx := strings.Index(p, " in "); inIdx >= 0 {
			p = p[:inIdx]
		}
		return cleanConflictPath(p)
	case strings.HasPrefix(rest, "Rename "):
		p := strings.TrimPrefix(rest, "Rename ")
		if arrow := strings.Index(p, "->"); arrow >= 0 {
			return cleanConflictPath(p[:arrow])
		}
	}
	return ""
}

func extractMarkerConflictPath(rest string) string {
	earliest := -1
	for _, marker := range []string{" deleted in ", " renamed to ", " added in "} {
		if pos := strings.Index(rest, marker); pos > 0 && (earliest < 0 || pos < earliest) {
			earliest = pos
		}
	}
	if earliest > 0 {
		return cleanConflictPath(rest[:earliest])
	}
	return ""
}

func cleanConflictPath(raw string) string {
	p := strings.TrimSpace(raw)
	p = strings.Trim(p, `"'`)
	return strings.TrimSpace(p)
}

func rawConflictReason(out string, err error) string {
	trimmed := strings.TrimSpace(out)
	if trimmed != "" {
		return truncateMsg(trimmed, maxRawConflictReasonLen)
	}
	if err != nil {
		return truncateMsg(fmt.Sprintf("merge conflict: %v", err), maxRawConflictReasonLen)
	}
	return ""
}

func summarizeGitConflict(out string, err error) string {
	lines := strings.Split(out, "\n")
	var conflicts []string
	for _, ln := range lines {
		ln = strings.TrimSpace(ln)
		if strings.HasPrefix(ln, "CONFLICT") {
			conflicts = append(conflicts, ln)
		}
	}
	if len(conflicts) > 0 {
		return truncateMsg(strings.Join(conflicts, "; "), 240)
	}
	if out != "" {
		return truncateMsg(out, 240)
	}
	return fmt.Sprintf("merge conflict: %v", err)
}

func truncateMsg(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
