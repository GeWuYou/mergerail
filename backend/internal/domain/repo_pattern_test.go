package domain

import "testing"

func TestIsRepoPatternSubset(t *testing.T) {
	cases := []struct {
		name   string
		parent string
		child  string
		want   bool
	}{
		{"wildcard covers anything", "*", "acme/app", true},
		{"wildcard slash covers anything", "*/*", "acme/*", true},
		{"child cannot widen to star", "acme/*", "*", false},
		{"child cannot widen to star slash star", "acme/*", "*/*", false},
		{"exact match", "acme/app", "ACME/APP", true},
		{"exact mismatch", "acme/app", "acme/other", false},
		{"org wildcard covers exact repo", "acme/*", "acme/app", true},
		{"org wildcard covers sub-prefix", "acme/*", "acme/app-*", true},
		{"org prefix covers narrower prefix", "acme/app-*", "acme/app-web-*", true},
		{"org prefix covers suffix match", "acme/app-*-prod", "acme/app-web-*-prod", true},
		{"child cannot widen prefix wildcard", "acme/app-*", "acme/*", false},
		{"child cannot widen single char wildcard to star", "acme/app-?", "acme/app-*", false},
		{"child cannot widen exact to question mark", "acme/app-1", "acme/app-?", false},
		{"single char wildcard covers exact", "acme/app-?", "acme/app-1", true},
		{"single char wildcard covers char class", "acme/app-?", "acme/app-[0-9]", true},
		{"char class covers literal", "acme/app-[a-z]", "acme/app-k", true},
		{"char class covers narrower class", "acme/app-[a-z]", "acme/app-[a-f]", true},
		{"char class rejects wider class", "acme/app-[a-f]", "acme/app-[a-z]", false},
		{"char class with star literal rejects star wildcard", "acme/app-[*a]", "acme/app-*", false},
		{"negated class rejects positive overlap", "acme/app-[^a-c]", "acme/app-[b-d]", false},
		{"negated class covers disjoint positive", "acme/app-[^a-c]", "acme/app-[d-f]", true},
		{"different org rejected", "acme/*", "other/*", false},
		{"different segment count rejected", "acme/*", "acme/sub/repo", false},
		{"escaped star literal", `acme/a\*b`, "acme/a*b", false},
		{"escaped star literal exact", `acme/a\*b`, `acme/a\*b`, true},
		{"invalid parent rejected", "acme/[unclosed", "acme/a", false},
		{"invalid child rejected", "acme/*", "acme/[unclosed", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsRepoPatternSubset(tc.parent, tc.child); got != tc.want {
				t.Fatalf("IsRepoPatternSubset(%q, %q) = %v, want %v", tc.parent, tc.child, got, tc.want)
			}
		})
	}
}
