package gitlab

import (
	"encoding/json"
	"testing"
)

func TestToPRAutoMergeEnabled(t *testing.T) {
	var mrMWPS apiMergeRequest
	if err := json.Unmarshal([]byte(`{
		"iid": 11,
		"state": "opened",
		"title": "feat: mwps",
		"merge_when_pipeline_succeeds": true,
		"source_branch": "feat",
		"target_branch": "main"
	}`), &mrMWPS); err != nil {
		t.Fatal(err)
	}
	if !toPR("acme", "app", mrMWPS).AutoMergeEnabled {
		t.Fatal("expected AutoMergeEnabled=true when merge_when_pipeline_succeeds=true")
	}

	var mrAuto apiMergeRequest
	if err := json.Unmarshal([]byte(`{
		"iid": 12,
		"state": "opened",
		"title": "feat: auto_merge_enabled",
		"auto_merge_enabled": true,
		"source_branch": "feat2",
		"target_branch": "main"
	}`), &mrAuto); err != nil {
		t.Fatal(err)
	}
	if !toPR("acme", "app", mrAuto).AutoMergeEnabled {
		t.Fatal("expected AutoMergeEnabled=true when auto_merge_enabled=true")
	}

	var mrOff apiMergeRequest
	if err := json.Unmarshal([]byte(`{
		"iid": 13,
		"state": "opened",
		"title": "feat: off",
		"source_branch": "feat3",
		"target_branch": "main"
	}`), &mrOff); err != nil {
		t.Fatal(err)
	}
	if toPR("acme", "app", mrOff).AutoMergeEnabled {
		t.Fatal("expected AutoMergeEnabled=false when both GitLab auto-merge flags are false")
	}
}
