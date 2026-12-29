package domain

import (
	"path"
	"strings"
	"unicode/utf8"
)

// IsRepoPatternCoveredByAny reports whether childPattern is guaranteed to match a subset
// of the repositories matched by at least one pattern in parentPatterns (case-insensitive).
// An empty parentPatterns slice means unrestricted access (always true).
func IsRepoPatternCoveredByAny(parentPatterns []string, childPattern string) bool {
	if len(parentPatterns) == 0 {
		return true
	}
	for _, parent := range parentPatterns {
		if IsRepoPatternSubset(parent, childPattern) {
			return true
		}
	}
	return false
}

// IsRepoPatternSubset reports whether every repository matched by child is guaranteed
// to also match parent under MatchRepoPattern semantics (case-insensitive path.Match).
// Fails closed (returns false) for malformed patterns or any pattern that could widen parent.
func IsRepoPatternSubset(parent, child string) bool {
	p := strings.ToLower(strings.TrimSpace(parent))
	c := strings.ToLower(strings.TrimSpace(child))
	if p == "" || c == "" {
		return false
	}
	if _, err := path.Match(p, "owner/repo"); err != nil {
		return false
	}
	if _, err := path.Match(c, "owner/repo"); err != nil {
		return false
	}
	if p == "*" || p == "*/*" {
		return true
	}
	if c == "*" || c == "*/*" {
		return false
	}

	pSegs := strings.Split(p, "/")
	cSegs := strings.Split(c, "/")
	if len(pSegs) != len(cSegs) {
		return false
	}
	for i := range pSegs {
		if !isGlobSegmentSubset(pSegs[i], cSegs[i]) {
			return false
		}
	}
	return true
}

type globTokKind uint8

const (
	globTokLit globTokKind = iota
	globTokAnyChar
	globTokAnySeq
	globTokClass
)

type globRange struct {
	lo rune
	hi rune
}

type globToken struct {
	kind    globTokKind
	lit     rune
	negated bool
	ranges  []globRange
}

func (t globToken) matchesRune(r rune) bool {
	switch t.kind {
	case globTokLit:
		return t.lit == r
	case globTokAnyChar:
		return true
	case globTokClass:
		matched := false
		for _, rg := range t.ranges {
			if r >= rg.lo && r <= rg.hi {
				matched = true
				break
			}
		}
		if t.negated {
			return !matched
		}
		return matched
	default:
		return false
	}
}

func (t globToken) isClassSubsetOf(parent globToken) bool {
	if parent.kind == globTokAnyChar {
		return true
	}
	if parent.kind != globTokClass {
		return false
	}
	if t.negated {
		if !parent.negated {
			return false
		}
		// Negated child is subset of negated parent iff parent's excluded chars are all excluded by child.
		return rangesCoveredBy(parent.ranges, t.ranges)
	}
	if parent.negated {
		// Positive child is subset of negated parent iff child has zero overlap with parent's excluded ranges.
		return !rangesOverlap(t.ranges, parent.ranges)
	}
	return rangesCoveredBy(t.ranges, parent.ranges)
}

func rangesOverlap(a, b []globRange) bool {
	for _, ra := range a {
		for _, rb := range b {
			if ra.lo <= rb.hi && rb.lo <= ra.hi {
				return true
			}
		}
	}
	return false
}

func rangesCoveredBy(need, cover []globRange) bool {
	for _, nr := range need {
		if !singleRangeCoveredBy(nr, cover) {
			return false
		}
	}
	return true
}

func singleRangeCoveredBy(target globRange, cover []globRange) bool {
	cur := target.lo
	for cur <= target.hi {
		progressed := false
		for _, cr := range cover {
			if cr.lo <= cur && cr.hi >= cur {
				if cr.hi >= target.hi {
					return true
				}
				cur = cr.hi + 1
				progressed = true
				break
			}
		}
		if !progressed {
			return false
		}
	}
	return true
}

func parseGlobSegment(seg string) ([]globToken, bool) {
	tokens := make([]globToken, 0, len(seg))
	i := 0
	for i < len(seg) {
		switch seg[i] {
		case '*':
			if len(tokens) == 0 || tokens[len(tokens)-1].kind != globTokAnySeq {
				tokens = append(tokens, globToken{kind: globTokAnySeq})
			}
			i++
		case '?':
			tokens = append(tokens, globToken{kind: globTokAnyChar})
			i++
		case '[':
			tok, nextIdx, ok := parseGlobCharClass(seg, i)
			if !ok {
				return nil, false
			}
			tokens = append(tokens, tok)
			i = nextIdx
		case '\\':
			i++
			if i >= len(seg) {
				return nil, false
			}
			r, sz := utf8.DecodeRuneInString(seg[i:])
			tokens = append(tokens, globToken{kind: globTokLit, lit: r})
			i += sz
		default:
			r, sz := utf8.DecodeRuneInString(seg[i:])
			tokens = append(tokens, globToken{kind: globTokLit, lit: r})
			i += sz
		}
	}
	return tokens, true
}

func parseGlobCharClass(seg string, start int) (globToken, int, bool) {
	i := start + 1
	if i >= len(seg) {
		return globToken{}, 0, false
	}
	negated := false
	if seg[i] == '^' || seg[i] == '!' {
		negated = true
		i++
	}
	var ranges []globRange
	for n := 0; i < len(seg); n++ {
		if seg[i] == ']' && n > 0 {
			return globToken{kind: globTokClass, negated: negated, ranges: ranges}, i + 1, true
		}
		lo, next, ok := readClassRune(seg, i)
		if !ok {
			return globToken{}, 0, false
		}
		i = next
		if i < len(seg) && seg[i] == '-' && i+1 < len(seg) && seg[i+1] != ']' {
			hi, nextHi, okHi := readClassRune(seg, i+1)
			if !okHi || hi < lo {
				return globToken{}, 0, false
			}
			ranges = append(ranges, globRange{lo: lo, hi: hi})
			i = nextHi
		} else {
			ranges = append(ranges, globRange{lo: lo, hi: lo})
		}
	}
	return globToken{}, 0, false
}

func readClassRune(seg string, i int) (rune, int, bool) {
	if i >= len(seg) {
		return 0, 0, false
	}
	if seg[i] == '\\' {
		i++
		if i >= len(seg) {
			return 0, 0, false
		}
	}
	r, sz := utf8.DecodeRuneInString(seg[i:])
	return r, i + sz, true
}

func isGlobSegmentSubset(parentSeg, childSeg string) bool {
	pToks, okP := parseGlobSegment(parentSeg)
	cToks, okC := parseGlobSegment(childSeg)
	if !okP || !okC {
		return false
	}
	// Memoized DP: memo[pi][ci] = 0 (unvisited), 1 (false), 2 (true).
	rows := len(pToks) + 1
	cols := len(cToks) + 1
	memo := make([]uint8, rows*cols)

	var solve func(pi, ci int) bool
	solve = func(pi, ci int) bool {
		idx := pi*cols + ci
		if memo[idx] != 0 {
			return memo[idx] == 2
		}
		res := false
		switch {
		case pi == len(pToks) && ci == len(cToks):
			res = true
		case pi < len(pToks) && pToks[pi].kind == globTokAnySeq:
			res = solve(pi+1, ci) || (ci < len(cToks) && solve(pi, ci+1))
		case pi == len(pToks) || ci == len(cToks):
			res = false
		default:
			pt := pToks[pi]
			ct := cToks[ci]
			if tokenIsSubset(pt, ct) {
				res = solve(pi+1, ci+1)
			}
		}
		if res {
			memo[idx] = 2
		} else {
			memo[idx] = 1
		}
		return res
	}
	return solve(0, 0)
}

func tokenIsSubset(parent, child globToken) bool {
	if child.kind == globTokAnySeq {
		return parent.kind == globTokAnySeq
	}
	switch parent.kind {
	case globTokAnyChar:
		return child.kind == globTokLit || child.kind == globTokAnyChar || child.kind == globTokClass
	case globTokLit:
		return child.kind == globTokLit && parent.lit == child.lit
	case globTokClass:
		switch child.kind {
		case globTokLit:
			return parent.matchesRune(child.lit)
		case globTokClass:
			return child.isClassSubsetOf(parent)
		default:
			return false
		}
	default:
		return false
	}
}
