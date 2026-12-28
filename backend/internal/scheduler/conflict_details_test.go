package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/gitops"
	"github.com/GeWuYou/mergerail/internal/store"
)

func TestBatchConflictEjection_StructuredDetailsConciseMessageAndRichPRComment(t *testing.T) {
	t.Run("multiple conflict files", testBatchConflictMultipleFiles)
	t.Run("single conflict file uses singular phrasing", testBatchConflictSingleFile)
	t.Run("generic conflict with zero parsed files", testBatchConflictGenericZeroFiles)
}

func testBatchConflictMultipleFiles(t *testing.T) {
	gp := domain.DefaultGlobalPolicy()
	gp.DryRun = false
	gp.BatchEnabled = true
	gp.BatchMaxSize = 3
	gp.BatchMinWaitSec = 0

	eng, ff, _, st := newTestHarness(t, gp, nil)
	rawGitOut := "CONFLICT (content): Merge conflict in backend/app.go\nCONFLICT (add/add): Merge conflict in docs/readme.md"
	eng.WithGitBuilder(newConflictTestBuilder(ff, "batch-clean-1-3", []gitops.ConflictedMember{{
		PRNumber:      2,
		HeadSHA:       "h2",
		Reason:        "CONFLICT (content): Merge conflict in backend/app.go; CONFLICT (add/add): Merge conflict in docs/readme.md",
		ConflictFiles: []string{"backend/app.go", "docs/readme.md"},
		RawReason:     rawGitOut,
	}}))
	seedThreePRBatchRepo(ff)

	ctx := context.Background()
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatalf("reconcile: %v", err)
	}

	batches, _ := st.ListActiveBatchesByRepo(ctx, "acme/app")
	if len(batches) != 1 {
		t.Fatalf("expected 1 active batch, got %d", len(batches))
	}
	candidateRef := domain.FormatCandidateRef(batches[0].ID)

	batchConflictEv, ejectedEv := findConflictAndEjectedEvents(t, st, "acme/app", 2)
	assertConflictEventDetails(t, "batch_conflict_ejected", batchConflictEv, candidateRef, "main", []string{"backend/app.go", "docs/readme.md"}, rawGitOut)
	assertConflictEventDetails(t, "ejected", ejectedEv, candidateRef, "main", []string{"backend/app.go", "docs/readme.md"}, rawGitOut)

	wantMsg := fmt.Sprintf("Merge conflict against `main` (2 files) during %s", candidateRef)
	if ejectedEv.Message != wantMsg || ejectedEv.MessageKey != "event_msg.ejected_merge_conflict" {
		t.Fatalf("unexpected ejected event: msg=%q key=%q", ejectedEv.Message, ejectedEv.MessageKey)
	}
	if ejectedEv.MessageParams["ref"] != candidateRef || ejectedEv.MessageParams["base"] != "main" ||
		ejectedEv.MessageParams["file_count"] != "2" || ejectedEv.MessageParams["first_file"] != "backend/app.go" {
		t.Fatalf("unexpected ejected MessageParams: %+v", ejectedEv.MessageParams)
	}

	hist, _, _ := st.ListTerminalQueueItems(ctx, store.HistoryFilter{RepoFullName: "acme/app", State: string(domain.StateEjected), Limit: 5})
	if len(hist) != 1 || hist[0].LastError != wantMsg || hist[0].LastErrorKey != "event_msg.ejected_merge_conflict" {
		t.Fatalf("unexpected terminal queue item error fields: %+v", hist)
	}

	comment := lastForgeComment(t, ff)
	for _, wantSubstr := range []string{"`backend/app.go`", "`docs/readme.md`", "Please rebase/merge `main` locally."} {
		if !strings.Contains(comment, wantSubstr) {
			t.Fatalf("expected PR eject comment to contain %q, got:\n%s", wantSubstr, comment)
		}
	}
}

func testBatchConflictSingleFile(t *testing.T) {
	msg, key, params := formatMergeConflictEventMessage("B-7", "main", []string{"go.mod"})
	if msg != "Merge conflict against `main` (1 file) during B-7" {
		t.Fatalf("unexpected singular message: %q", msg)
	}
	if key != "event_msg.ejected_merge_conflict" || params["file_count"] != "1" || params["first_file"] != "go.mod" {
		t.Fatalf("unexpected singular localization: key=%q params=%+v", key, params)
	}
}

func testBatchConflictGenericZeroFiles(t *testing.T) {
	gp := domain.DefaultGlobalPolicy()
	gp.DryRun = false
	gp.BatchEnabled = true
	gp.BatchMaxSize = 3
	gp.BatchMinWaitSec = 0

	eng, ff, _, st := newTestHarness(t, gp, nil)
	eng.WithGitBuilder(newConflictTestBuilder(ff, "batch-clean-generic", []gitops.ConflictedMember{
		{PRNumber: 2, HeadSHA: "h2", Reason: "fatal: refusing to merge unrelated histories"},
	}))
	seedThreePRBatchRepo(ff)

	ctx := context.Background()
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	batches, _ := st.ListActiveBatchesByRepo(ctx, "acme/app")
	candidateRef := domain.FormatCandidateRef(batches[0].ID)

	events, _, _ := st.ListEvents(ctx, store.EventFilter{RepoFullName: "acme/app", PRNumber: 2, Kind: string(domain.QueueEventEjected), Limit: 5})
	if len(events) != 1 {
		t.Fatalf("expected 1 ejected event, got %d", len(events))
	}
	ev := events[0]
	wantMsg := fmt.Sprintf("Merge conflict against `main` during %s", candidateRef)
	if ev.Message != wantMsg || ev.MessageKey != "event_msg.ejected_merge_conflict_generic" {
		t.Fatalf("unexpected generic conflict event: msg=%q key=%q", ev.Message, ev.MessageKey)
	}
	if ev.MessageParams["ref"] != candidateRef || ev.MessageParams["base"] != "main" {
		t.Fatalf("unexpected generic MessageParams: %+v", ev.MessageParams)
	}
	if !strings.Contains(ev.DetailsJSON, `"conflict_files":[]`) || !strings.Contains(ev.DetailsJSON, "refusing to merge unrelated histories") {
		t.Fatalf("unexpected generic DetailsJSON: %s", ev.DetailsJSON)
	}

	comment := lastForgeComment(t, ff)
	if !strings.Contains(comment, "refusing to merge unrelated histories") || !strings.Contains(comment, "Please rebase/merge `main` locally.") {
		t.Fatalf("expected full reason + rebase hint in PR comment, got:\n%s", comment)
	}
}

func newConflictTestBuilder(ff *fakeForge, sha string, conflicted []gitops.ConflictedMember) *fakeGitBuilder {
	return &fakeGitBuilder{
		fn: func(_ context.Context, req gitops.BuildBatchRequest) (gitops.BuildBatchResult, error) {
			ff.mu.Lock()
			ff.branches[req.Owner+"/"+req.Repo+":"+req.BatchBranch] = sha
			ff.mu.Unlock()
			return gitops.BuildBatchResult{
				BatchHeadSHA: sha,
				Included: []gitops.BuiltMember{
					{PRNumber: 1, HeadSHA: "h1", CommitSHA: "c1"},
					{PRNumber: 3, HeadSHA: "h3", CommitSHA: "c3"},
				},
				Conflicted: conflicted,
			}, nil
		},
	}
}

func seedThreePRBatchRepo(ff *fakeForge) {
	ff.addRepo("acme/app", "main-0")
	q := []forge.Label{{ID: 1, Name: "merge-queue"}}
	ff.addPR("acme/app", forge.PullRequest{Number: 1, Title: "PR 1", HeadSHA: "h1", MergeBase: "main-0", Mergeable: true, Labels: q})
	ff.addPR("acme/app", forge.PullRequest{Number: 2, Title: "PR 2 Conflict", HeadSHA: "h2", MergeBase: "main-0", Mergeable: true, Labels: q})
	ff.addPR("acme/app", forge.PullRequest{Number: 3, Title: "PR 3", HeadSHA: "h3", MergeBase: "main-0", Mergeable: true, Labels: q})
}

func findConflictAndEjectedEvents(t *testing.T, st store.Store, repo string, pr int) (batchConflictEv, ejectedEv *domain.AuditEvent) {
	t.Helper()
	events, _, err := st.ListEvents(context.Background(), store.EventFilter{RepoFullName: repo, PRNumber: pr, Limit: 20})
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	for i := range events {
		switch events[i].Kind {
		case string(domain.QueueEventBatchConflictEjected):
			batchConflictEv = &events[i]
		case string(domain.QueueEventEjected):
			ejectedEv = &events[i]
		}
	}
	if batchConflictEv == nil || ejectedEv == nil {
		t.Fatalf("expected both batch_conflict_ejected and ejected events, got %+v", events)
	}
	return batchConflictEv, ejectedEv
}

func assertConflictEventDetails(t *testing.T, label string, ev *domain.AuditEvent, wantRef, wantBase string, wantFiles []string, wantRaw string) {
	t.Helper()
	var details mergeConflictEventDetails
	if err := json.Unmarshal([]byte(ev.DetailsJSON), &details); err != nil {
		t.Fatalf("%s DetailsJSON unmarshal failed (%q): %v", label, ev.DetailsJSON, err)
	}
	if details.Schema != 1 || details.Type != "merge_conflict" || details.BatchRef != wantRef || details.BaseBranch != wantBase {
		t.Fatalf("%s unexpected DetailsJSON metadata: %+v", label, details)
	}
	if len(details.ConflictFiles) != len(wantFiles) {
		t.Fatalf("%s unexpected conflict_files: %+v want %+v", label, details.ConflictFiles, wantFiles)
	}
	for i := range wantFiles {
		if details.ConflictFiles[i] != wantFiles[i] {
			t.Fatalf("%s conflict_files[%d] = %q want %q", label, i, details.ConflictFiles[i], wantFiles[i])
		}
	}
	if details.RawReason != wantRaw {
		t.Fatalf("%s unexpected raw_reason: %q want %q", label, details.RawReason, wantRaw)
	}
}

func lastForgeComment(t *testing.T, ff *fakeForge) string {
	t.Helper()
	ff.mu.Lock()
	defer ff.mu.Unlock()
	if len(ff.comments) == 0 {
		t.Fatal("expected eject PR comment to be posted")
	}
	return ff.comments[len(ff.comments)-1]
}

func TestSerialConflictEjection_PersistsStructuredDetailsAndRichComment(t *testing.T) {
	gp := domain.DefaultGlobalPolicy()
	gp.DryRun = false
	gp.BatchEnabled = false
	gp.CancelSupersededMainCI = false

	eng, ff, _, st := newTestHarness(t, gp, nil)
	ff.addRepo("acme/app", "main-1")
	ff.addPR("acme/app", forge.PullRequest{
		Number:     4,
		Title:      "PR 4 Serial Conflict",
		BaseBranch: "main",
		HeadBranch: "feat/conflict",
		HeadSHA:    "h4",
		MergeBase:  "main-0",
		Mergeable:  false,
		Labels:     []forge.Label{{ID: 1, Name: "merge-queue"}},
	})
	ff.conflictPRs["acme/app#4"] = true

	ctx := context.Background()
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatalf("reconcile: %v", err)
	}

	events, _, err := st.ListEvents(ctx, store.EventFilter{RepoFullName: "acme/app", PRNumber: 4, Kind: string(domain.QueueEventEjected), Limit: 5})
	if err != nil || len(events) != 1 {
		t.Fatalf("expected 1 ejected event, got %+v err=%v", events, err)
	}
	ev := events[0]
	if ev.Message != "Merge conflict against `main`" {
		t.Fatalf("expected concise serial conflict message, got %q", ev.Message)
	}
	var details mergeConflictEventDetails
	if err := json.Unmarshal([]byte(ev.DetailsJSON), &details); err != nil {
		t.Fatalf("unmarshal serial DetailsJSON (%q): %v", ev.DetailsJSON, err)
	}
	if details.Schema != 1 || details.Type != "merge_conflict" || details.BaseBranch != "main" || details.RawReason == "" {
		t.Fatalf("unexpected serial conflict details: %+v", details)
	}
	comment := lastForgeComment(t, ff)
	if !strings.Contains(comment, "git merge origin/main") {
		t.Fatalf("expected full local merge guidance in PR comment, got:\n%s", comment)
	}
}
