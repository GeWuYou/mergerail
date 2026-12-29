package postgres

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// encodeAllowedReposPGParam compiles domain.MatchRepoPattern globs into
// (unrestricted, jsonArrayOfPOSIXRegexes) for PostgreSQL jsonb_array_elements_text($N::jsonb)
// with POSIX regex matching (`~`), preserving exact case-insensitive path.Match semantics.
// When len(allowedRepos) == 0, unrestricted is true and regexJSON is "[]".
// When allowedRepos contains only blank entries, unrestricted is false and regexJSON is "[]" (fail-closed).
func encodeAllowedReposPGParam(allowedRepos []string) (bool, string) {
	if len(allowedRepos) == 0 {
		return true, "[]"
	}
	patterns := make([]string, 0, len(allowedRepos))
	for _, raw := range allowedRepos {
		p := strings.ToLower(strings.TrimSpace(raw))
		if p == "" {
			continue
		}
		if p == "*" || p == "*/*" {
			return true, "[]"
		}
		patterns = append(patterns, globToPGPOSIXRegex(p))
	}
	if len(patterns) == 0 {
		return false, "[]"
	}
	raw, err := json.Marshal(patterns)
	if err != nil {
		return false, "[]"
	}
	return false, string(raw)
}

func globToPGPOSIXRegex(pattern string) string {
	segs := strings.Split(pattern, "/")
	var b strings.Builder
	b.Grow(len(pattern)*2 + 4)
	b.WriteByte('^')
	for idx, seg := range segs {
		if idx > 0 {
			b.WriteByte('/')
		}
		writeGlobSegmentRegex(&b, seg)
	}
	b.WriteByte('$')
	return b.String()
}

func writeGlobSegmentRegex(b *strings.Builder, seg string) {
	for i := 0; i < len(seg); {
		switch seg[i] {
		case '*':
			b.WriteString("[^/]*")
			i++
		case '?':
			b.WriteString("[^/]")
			i++
		case '\\':
			i++
			if i < len(seg) {
				r, sz := utf8.DecodeRuneInString(seg[i:])
				writeEscapedPOSIXRune(b, r)
				i += sz
			}
		case '[':
			next, ok := writeGlobClassRegex(b, seg, i)
			if ok {
				i = next
				continue
			}
			b.WriteString(`\[`)
			i++
		default:
			r, sz := utf8.DecodeRuneInString(seg[i:])
			writeEscapedPOSIXRune(b, r)
			i += sz
		}
	}
}

func writeGlobClassRegex(b *strings.Builder, seg string, start int) (int, bool) {
	end := findGlobClassEnd(seg, start+1)
	if end < 0 {
		return start, false
	}
	inner := seg[start+1 : end]
	if inner == "" {
		return start, false
	}
	negated := false
	if inner[0] == '^' || inner[0] == '!' {
		negated = true
		inner = inner[1:]
	}
	if inner == "" {
		return start, false
	}
	b.WriteByte('[')
	if negated {
		b.WriteByte('^')
	}
	for i := 0; i < len(inner); {
		if inner[i] == '\\' && i+1 < len(inner) {
			i++
		}
		r, sz := utf8.DecodeRuneInString(inner[i:])
		if r == '/' {
			i += sz
			continue
		}
		if r == '\\' || r == '[' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
		i += sz
	}
	b.WriteByte(']')
	return end + 1, true
}

func findGlobClassEnd(seg string, i int) int {
	if i < len(seg) && (seg[i] == '^' || seg[i] == '!') {
		i++
	}
	for first := true; i < len(seg); first = false {
		if seg[i] == ']' && !first {
			return i
		}
		if seg[i] == '\\' && i+1 < len(seg) {
			i += 2
			continue
		}
		_, sz := utf8.DecodeRuneInString(seg[i:])
		i += sz
	}
	return -1
}

func writeEscapedPOSIXRune(b *strings.Builder, r rune) {
	switch r {
	case '.', '+', '*', '?', '^', '$', '(', ')', '[', ']', '{', '}', '|', '\\':
		b.WriteByte('\\')
	}
	b.WriteRune(r)
}
