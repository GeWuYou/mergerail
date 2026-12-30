package domain

import "strings"

// NormalizeSortDir validates and normalizes an optional sort direction ("asc" or "desc", defaulting to "desc").
func NormalizeSortDir(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "desc":
		return "desc", true
	case "asc":
		return "asc", true
	default:
		return "", false
	}
}

// NormalizeEventSort validates and normalizes sort_by and sort_dir for GET /api/v1/events.
func NormalizeEventSort(sortBy, sortDir string) (by, dir string, ok bool) {
	dir, ok = NormalizeSortDir(sortDir)
	if !ok {
		return "", "", false
	}
	switch strings.ToLower(strings.TrimSpace(sortBy)) {
	case "", "time":
		return "time", dir, true
	case "repo", "kind", "actor":
		return strings.ToLower(strings.TrimSpace(sortBy)), dir, true
	default:
		return "", "", false
	}
}

// EventSortKey returns a canonical "<sort_by>:<sort_dir>" key for SQL switch allowlists, falling back to "time:desc".
func EventSortKey(sortBy, sortDir string) string {
	by, dir, ok := NormalizeEventSort(sortBy, sortDir)
	if !ok {
		return "time:desc"
	}
	return by + ":" + dir
}

// NormalizeSecurityAuditSort validates and normalizes sort_by and sort_dir for GET /api/v1/audit-logs.
func NormalizeSecurityAuditSort(sortBy, sortDir string) (by, dir string, ok bool) {
	dir, ok = NormalizeSortDir(sortDir)
	if !ok {
		return "", "", false
	}
	switch strings.ToLower(strings.TrimSpace(sortBy)) {
	case "", "time":
		return "time", dir, true
	case "category", "action", "outcome", "actor", "target":
		return strings.ToLower(strings.TrimSpace(sortBy)), dir, true
	default:
		return "", "", false
	}
}

// SecurityAuditSortKey returns a canonical "<sort_by>:<sort_dir>" key for SQL switch allowlists, falling back to "time:desc".
func SecurityAuditSortKey(sortBy, sortDir string) string {
	by, dir, ok := NormalizeSecurityAuditSort(sortBy, sortDir)
	if !ok {
		return "time:desc"
	}
	return by + ":" + dir
}

// NormalizeHistorySort validates and normalizes sort_by and sort_dir for GET /api/v1/queues/history.
func NormalizeHistorySort(sortBy, sortDir string) (by, dir string, ok bool) {
	dir, ok = NormalizeSortDir(sortDir)
	if !ok {
		return "", "", false
	}
	switch strings.ToLower(strings.TrimSpace(sortBy)) {
	case "", "completed":
		return "completed", dir, true
	case "pr", "state", "duration":
		return strings.ToLower(strings.TrimSpace(sortBy)), dir, true
	default:
		return "", "", false
	}
}

// HistorySortKey returns a canonical "<sort_by>:<sort_dir>" key for SQL switch allowlists, falling back to "completed:desc".
func HistorySortKey(sortBy, sortDir string) string {
	by, dir, ok := NormalizeHistorySort(sortBy, sortDir)
	if !ok {
		return "completed:desc"
	}
	return by + ":" + dir
}
