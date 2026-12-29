package forge

import (
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	// MaxActionJobLogTotalReadBytes caps total bytes drained from a job log stream.
	MaxActionJobLogTotalReadBytes = 4 << 20
	// MaxActionJobLogReadBytes caps tail bytes retained in memory before sanitization.
	MaxActionJobLogReadBytes = 256 << 10
	maxActionJobLogLines     = 40
	maxActionJobLogBytes     = 3072
)

var (
	ansiCSIRegex    = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	ansiOSCRegex    = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
	leadingTimeRe   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})\s+`)
	bearerSecretRe  = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]+`)
	tokenSecretRe   = regexp.MustCompile(`(?i)\btoken\s+[A-Za-z0-9._~+/=-]{8,}`)
	prefixedTokenRe = regexp.MustCompile(`\b(ghp|gho|ghu|ghs|ghr|mrk|glpat)_[A-Za-z0-9_-]+`)
	kvSecretRe      = regexp.MustCompile(`(?i)\b(password|secret|api[_-]?key|access[_-]?token)(\s*[:=]\s*)(\S+)`)
)

// ReadBoundedLogTail drains up to maxTotal bytes while retaining at most the last maxTail bytes in memory.
func ReadBoundedLogTail(r io.Reader, maxTotal, maxTail int) ([]byte, error) {
	if maxTail <= 0 {
		return nil, nil
	}
	limited := io.LimitReader(r, int64(maxTotal))
	buf := make([]byte, 0, min(maxTail, 32<<10))
	chunk := make([]byte, 32<<10)
	for {
		n, err := limited.Read(chunk)
		if n > 0 {
			buf = append(buf, chunk[:n]...)
			if len(buf) > maxTail*2 {
				copy(buf, buf[len(buf)-maxTail:])
				buf = buf[:maxTail]
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	if len(buf) > maxTail {
		buf = buf[len(buf)-maxTail:]
	}
	return buf, nil
}

// SanitizeActionJobLogTail strips ANSI escape codes, redacts secrets, trims teardown boilerplate,
// and selects a bounded UTF-8 safe failure log window.
func SanitizeActionJobLogTail(raw string) string {
	clean := ansiOSCRegex.ReplaceAllString(raw, "")
	clean = ansiCSIRegex.ReplaceAllString(clean, "")
	clean = strings.ReplaceAll(clean, "\r\n", "\n")
	clean = strings.ReplaceAll(clean, "\r", "\n")

	lines := strings.Split(clean, "\n")
	nonEmpty := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimRight(line, " \t")
		if strings.TrimSpace(trimmed) == "" {
			continue
		}
		nonEmpty = append(nonEmpty, redactLogSecrets(trimmed))
	}
	if len(nonEmpty) == 0 {
		return ""
	}
	cleaned := stripTrailingPostJobLines(nonEmpty)
	if len(cleaned) == 0 {
		cleaned = nonEmpty
	}
	selected := selectFailureLogWindow(cleaned, maxActionJobLogLines)
	joined := strings.Join(selected, "\n")
	return capTailUTF8Bytes(joined, maxActionJobLogBytes)
}

func stripLogTimestamp(line string) string {
	return strings.TrimSpace(leadingTimeRe.ReplaceAllString(strings.TrimSpace(line), ""))
}

func isPostJobBoilerplateStart(body string) bool {
	low := strings.ToLower(body)
	for _, prefix := range []string{
		"run post ",
		"##[group]run post ",
		"post job cleanup",
		"cleaning up container for job",
		"run actions/upload-artifact",
		"run https://github.com/actions/upload-artifact",
		"##[group]run actions/upload-artifact",
		"##[group]run https://github.com/actions/upload-artifact",
		"with the provided path, there will be",
		"starting artifact upload",
		"file upload process has finished",
		"artifact has been finalized",
	} {
		if strings.HasPrefix(low, prefix) {
			return true
		}
	}
	return false
}

func isTrailingRunnerFooter(body string) bool {
	low := strings.ToLower(body)
	return low == "job failed" ||
		(strings.HasPrefix(low, "job '") && strings.HasSuffix(low, "' failed")) ||
		strings.HasPrefix(low, "cleaning up container for job")
}

func stripTrailingPostJobLines(lines []string) []string {
	end := len(lines)
	for end > 0 && isTrailingRunnerFooter(stripLogTimestamp(lines[end-1])) {
		end--
	}
	cut := end
	for {
		found := -1
		for i := cut - 1; i >= 0; i-- {
			body := stripLogTimestamp(lines[i])
			if isPostJobBoilerplateStart(body) {
				found = i
				break
			}
			if isFailureAnchorLine(body) {
				break
			}
		}
		if found <= 0 {
			break
		}
		if found > 0 {
			prevLow := strings.ToLower(stripLogTimestamp(lines[found-1]))
			if strings.Contains(prevLow, "upload-artifact") || strings.Contains(prevLow, "preserve tests and diagnostics") {
				found--
			}
		}
		cut = found
	}
	if cut == 0 {
		return lines
	}
	return lines[:cut]
}

func isFailureAnchorLine(body string) bool {
	low := strings.ToLower(body)
	for _, needle := range []string{
		"##[error]",
		"process completed with exit code",
		"--- fail:",
		"fail:",
		"failed!",
		"assertionerror",
		"error cs",
		"traceback (most recent call last)",
		"panic:",
	} {
		if strings.Contains(low, needle) {
			return true
		}
	}
	if strings.HasPrefix(low, "error:") || strings.HasPrefix(low, "fatal:") || strings.Contains(low, "exit code ") {
		return true
	}
	return false
}

func selectFailureLogWindow(lines []string, maxLines int) []string {
	if len(lines) <= maxLines {
		return lines
	}
	anchor := -1
	for i := len(lines) - 1; i >= 0; i-- {
		if isFailureAnchorLine(stripLogTimestamp(lines[i])) {
			anchor = i
			break
		}
	}
	if anchor < 0 {
		return lines[len(lines)-maxLines:]
	}
	end := min(len(lines), anchor+10)
	start := max(0, end-maxLines)
	return lines[start:end]
}

func redactLogSecrets(line string) string {
	out := bearerSecretRe.ReplaceAllString(line, "Bearer [REDACTED]")
	out = tokenSecretRe.ReplaceAllString(out, "token [REDACTED]")
	out = prefixedTokenRe.ReplaceAllString(out, "${1}_[REDACTED]")
	out = kvSecretRe.ReplaceAllString(out, "${1}${2}[REDACTED]")
	return out
}

func capTailUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	start := len(s) - maxBytes
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return s[start:]
}
