package github

import (
	"encoding/json"
	"testing"
)

func TestToPRAutoMergeEnabled(t *testing.T) {
	var prEnabled apiPullRequest
	if err := json.Unmarshal([]byte(`{
		"number": 42,
		"state": "open",
		"title": "feat: auto-merge",
		"auto_merge": {"enabled_by": {"login": "alice"}, "merge_method": "squash"},
		"base": {"ref": "main", "sha": "base1"},
		"head": {"ref": "feat", "sha": "head1"}
	}`), &prEnabled); err != nil {
		t.Fatal(err)
	}
	if !toPR(prEnabled).AutoMergeEnabled {
		t.Fatal("expected AutoMergeEnabled=true when GitHub auto_merge object is non-null")
	}

	var prDisabled apiPullRequest
	if err := json.Unmarshal([]byte(`{
		"number": 43,
		"state": "open",
		"title": "feat: manual",
		"auto_merge": null,
		"base": {"ref": "main", "sha": "base1"},
		"head": {"ref": "feat2", "sha": "head2"}
	}`), &prDisabled); err != nil {
		t.Fatal(err)
	}
	if toPR(prDisabled).AutoMergeEnabled {
		t.Fatal("expected AutoMergeEnabled=false when GitHub auto_merge is null")
	}
}
