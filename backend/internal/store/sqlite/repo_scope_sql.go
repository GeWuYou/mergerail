package sqlite

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// Compile-time constant SQL predicates for allowed_repos filtering via SQLite json_each(?).
// When the parameter is "" (empty allowedRepos), (? = ”) short-circuits to true without scanning JSON.
// When non-empty (JSON array of compiled glob specs), EXISTS evaluates case-insensitive path.Match rules.
const allowedRepoFullNameSQL = `(? = '' OR EXISTS (
	SELECT 1 FROM json_each(?) AS p
	WHERE repo_full_name != ''
	  AND (
		json_extract(p.value, '$.k') = 'all'
		OR (json_extract(p.value, '$.k') = 's1' AND instr(repo_full_name, '/') = 0 AND lower(repo_full_name) GLOB json_extract(p.value, '$.a'))
		OR (json_extract(p.value, '$.k') = 's2' AND instr(repo_full_name, '/') > 0 AND instr(substr(repo_full_name, instr(repo_full_name, '/') + 1), '/') = 0 AND lower(substr(repo_full_name, 1, instr(repo_full_name, '/') - 1)) GLOB json_extract(p.value, '$.a') AND lower(substr(repo_full_name, instr(repo_full_name, '/') + 1)) GLOB json_extract(p.value, '$.b'))
		OR (json_extract(p.value, '$.k') = 'sn' AND (length(repo_full_name) - length(replace(repo_full_name, '/', ''))) = json_extract(p.value, '$.n') AND lower(repo_full_name) GLOB json_extract(p.value, '$.a'))
	  )
))`

const allowedKnownRepoFullNameSQL = `(? = '' OR EXISTS (
	SELECT 1 FROM json_each(?) AS p
	WHERE full_name != ''
	  AND (
		json_extract(p.value, '$.k') = 'all'
		OR (json_extract(p.value, '$.k') = 's1' AND instr(full_name, '/') = 0 AND lower(full_name) GLOB json_extract(p.value, '$.a'))
		OR (json_extract(p.value, '$.k') = 's2' AND instr(full_name, '/') > 0 AND instr(substr(full_name, instr(full_name, '/') + 1), '/') = 0 AND lower(substr(full_name, 1, instr(full_name, '/') - 1)) GLOB json_extract(p.value, '$.a') AND lower(substr(full_name, instr(full_name, '/') + 1)) GLOB json_extract(p.value, '$.b'))
		OR (json_extract(p.value, '$.k') = 'sn' AND (length(full_name) - length(replace(full_name, '/', ''))) = json_extract(p.value, '$.n') AND lower(full_name) GLOB json_extract(p.value, '$.a'))
	  )
))`

type compiledRepoGlobSpec struct {
	Kind       string `json:"k"`
	A          string `json:"a,omitempty"`
	B          string `json:"b,omitempty"`
	SlashCount int    `json:"n,omitempty"`
}

// encodeAllowedReposSQLParam compiles allowedRepos globs into a JSON parameter for allowedRepoFullNameSQL.
// Returns "" when unrestricted (len == 0) and "[]" (fail-closed) if all supplied patterns are blank.
func encodeAllowedReposSQLParam(allowedRepos []string) string {
	if len(allowedRepos) == 0 {
		return ""
	}
	specs := make([]compiledRepoGlobSpec, 0, len(allowedRepos))
	for _, raw := range allowedRepos {
		p := strings.ToLower(strings.TrimSpace(raw))
		if p == "" {
			continue
		}
		if p == "*" || p == "*/*" {
			b, _ := json.Marshal([]compiledRepoGlobSpec{{Kind: "all"}})
			return string(b)
		}
		segs := strings.Split(p, "/")
		switch len(segs) {
		case 1:
			specs = append(specs, compiledRepoGlobSpec{Kind: "s1", A: pathSegToSQLiteGlob(segs[0])})
		case 2:
			specs = append(specs, compiledRepoGlobSpec{
				Kind: "s2",
				A:    pathSegToSQLiteGlob(segs[0]),
				B:    pathSegToSQLiteGlob(segs[1]),
			})
		default:
			parts := make([]string, len(segs))
			for i, seg := range segs {
				parts[i] = pathSegToSQLiteGlob(seg)
			}
			specs = append(specs, compiledRepoGlobSpec{
				Kind:       "sn",
				A:          strings.Join(parts, "/"),
				SlashCount: len(segs) - 1,
			})
		}
	}
	if len(specs) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(specs)
	return string(b)
}

// pathSegToSQLiteGlob converts a single path.Match segment (already lowercased, containing no '/')
// into an equivalent SQLite GLOB pattern.
func pathSegToSQLiteGlob(seg string) string {
	var b strings.Builder
	b.Grow(len(seg) + 4)
	for i := 0; i < len(seg); {
		switch seg[i] {
		case '\\':
			i = writeEscapedPathSegmentRune(&b, seg, i+1)
		case '[':
			i = writeSQLiteGlobCharClass(&b, seg, i+1)
		default:
			r, sz := utf8.DecodeRuneInString(seg[i:])
			b.WriteRune(r)
			i += sz
		}
	}
	return b.String()
}

func writeEscapedPathSegmentRune(b *strings.Builder, seg string, i int) int {
	if i >= len(seg) {
		return i
	}
	r, sz := utf8.DecodeRuneInString(seg[i:])
	writeEscapedSQLiteGlobRune(b, r)
	return i + sz
}

func writeSQLiteGlobCharClass(b *strings.Builder, seg string, i int) int {
	b.WriteByte('[')
	if i < len(seg) && (seg[i] == '^' || seg[i] == '!') {
		b.WriteByte('^')
		i++
	}
	for first := true; i < len(seg); first = false {
		if seg[i] == ']' && !first {
			b.WriteByte(']')
			return i + 1
		}
		if seg[i] == '\\' && i+1 < len(seg) {
			i++
		}
		r, sz := utf8.DecodeRuneInString(seg[i:])
		b.WriteRune(r)
		i += sz
	}
	return i
}

func writeEscapedSQLiteGlobRune(b *strings.Builder, r rune) {
	switch r {
	case '*', '?', '[':
		b.WriteByte('[')
		b.WriteRune(r)
		b.WriteByte(']')
	default:
		b.WriteRune(r)
	}
}
