package handler

import (
	"testing"

	"github.com/GeWuYou/mergerail/internal/api/generated"
)

func TestParseLinkRepoOptionsAutoMerge(t *testing.T) {
	mode := generated.LinkRepoRequestEnrollmentModeAutoMerge
	opts, err := parseLinkRepoOptions(&generated.LinkRepoRequest{EnrollmentMode: &mode})
	if err != nil {
		t.Fatalf("parseLinkRepoOptions(auto_merge) returned error: %v", err)
	}
	if opts.enrollMode == nil || *opts.enrollMode != "auto_merge" {
		t.Fatalf("expected enrollMode=auto_merge, got %v", opts.enrollMode)
	}
}
