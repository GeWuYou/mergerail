package gitops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GeWuYou/mergerail/internal/domain"
)

func setupRevertBareRepo(t *testing.T) (bareDir, workDir string) {
	t.Helper()
	root := t.TempDir()
	bareDir = filepath.Join(root, "remote.git")
	workDir = filepath.Join(root, "work")
	if err := os.MkdirAll(bareDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(workDir, 0o750); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, bareDir, "init", "--bare", "--initial-branch=main")
	runGitTest(t, workDir, "init", "--initial-branch=main")
	runGitTest(t, workDir, "remote", "add", "origin", bareDir)

	if err := os.WriteFile(filepath.Join(workDir, "app.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, workDir, "add", ".")
	runGitTest(t, workDir, "commit", "-m", "initial commit")
	runGitTest(t, workDir, "push", "origin", "main")
	return bareDir, workDir
}

func TestBuildRevertBranch_NormalCommitAndBranchNaming(t *testing.T) {
	bareDir, workDir := setupRevertBareRepo(t)
	if err := os.WriteFile(filepath.Join(workDir, "feature.txt"), []byte("bad change\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, workDir, "add", ".")
	runGitTest(t, workDir, "commit", "-m", "feat: introduce regression")
	badSHA := runGitTest(t, workDir, "rev-parse", "HEAD")
	runGitTest(t, workDir, "push", "origin", "main")

	builder := NewLocalExecBuilder(t.TempDir(), func(_, _ string) string { return bareDir })

	res, err := builder.BuildRevertBranch(context.Background(), RevertCommitRequest{
		Owner:      "acme",
		Repo:       "app",
		BaseBranch: "main",
		CommitSHA:  badSHA,
		PRNumber:   42,
		Reason:     "post-merge smoke test failed",
	})
	if err != nil {
		t.Fatalf("BuildRevertBranch failed: %v", err)
	}
	wantBranch := "revert/pr-42-" + badSHA[:7]
	if res.RevertBranch != wantBranch || res.WasMerge || res.RevertSHA == "" {
		t.Fatalf("unexpected revert result: %+v (want branch=%q)", res, wantBranch)
	}

	pushedSHA := runGitTest(t, bareDir, "rev-parse", "refs/heads/"+wantBranch)
	if pushedSHA != res.RevertSHA {
		t.Fatalf("remote branch SHA=%s, want %s", pushedSHA, res.RevertSHA)
	}
	tree := runGitTest(t, bareDir, "ls-tree", "--name-only", pushedSHA)
	if strings.Contains(tree, "feature.txt") {
		t.Fatalf("expected reverted tree not to contain feature.txt, got:\n%s", tree)
	}

	// PRNumber == 0 omits the pr-<N> segment.
	resNoPR, err := builder.BuildRevertBranch(context.Background(), RevertCommitRequest{
		Owner:      "acme",
		Repo:       "app",
		BaseBranch: "main",
		CommitSHA:  badSHA[:12],
	})
	if err != nil {
		t.Fatalf("BuildRevertBranch (no PR) failed: %v", err)
	}
	if resNoPR.RevertBranch != "revert/"+badSHA[:7] || resNoPR.WasMerge {
		t.Fatalf("unexpected revert result without PRNumber: %+v", resNoPR)
	}
}

func TestBuildRevertBranch_MergeCommitUsesFirstParent(t *testing.T) {
	bareDir, workDir := setupRevertBareRepo(t)

	// Create a feature branch, add a file, and merge --no-ff into main.
	runGitTest(t, workDir, "checkout", "-b", "feat/merge-me", "main")
	if err := os.WriteFile(filepath.Join(workDir, "merged.txt"), []byte("merged feature\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, workDir, "add", ".")
	runGitTest(t, workDir, "commit", "-m", "feat: add merged.txt")

	runGitTest(t, workDir, "checkout", "main")
	runGitTest(t, workDir, "merge", "--no-ff", "feat/merge-me", "-m", "Merge pull request #77")
	mergeSHA := runGitTest(t, workDir, "rev-parse", "HEAD")
	runGitTest(t, workDir, "push", "origin", "main")

	builder := NewLocalExecBuilder(t.TempDir(), func(_, _ string) string { return bareDir })
	res, err := builder.BuildRevertBranch(context.Background(), RevertCommitRequest{
		Owner:      "acme",
		Repo:       "app",
		BaseBranch: "main",
		CommitSHA:  mergeSHA,
		PRNumber:   77,
	})
	if err != nil {
		t.Fatalf("BuildRevertBranch merge commit failed: %v", err)
	}
	if !res.WasMerge {
		t.Fatalf("expected WasMerge=true for merge commit %s, got %+v", mergeSHA, res)
	}
	wantBranch := "revert/pr-77-" + mergeSHA[:7]
	if res.RevertBranch != wantBranch || res.RevertSHA == "" {
		t.Fatalf("unexpected merge revert result: %+v", res)
	}
	tree := runGitTest(t, bareDir, "ls-tree", "--name-only", "refs/heads/"+wantBranch)
	if strings.Contains(tree, "merged.txt") || !strings.Contains(tree, "app.txt") {
		t.Fatalf("expected merged.txt removed and app.txt intact, got:\n%s", tree)
	}
}

func TestBuildRevertBranch_ConflictReturnsErrMergeConflictAndCleansUp(t *testing.T) {
	bareDir, workDir := setupRevertBareRepo(t)

	// Commit 1 edits app.txt; Commit 2 edits the same line -> reverting Commit 1 conflicts.
	if err := os.WriteFile(filepath.Join(workDir, "app.txt"), []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, workDir, "add", ".")
	runGitTest(t, workDir, "commit", "-m", "change v1 -> v2")
	commit1 := runGitTest(t, workDir, "rev-parse", "HEAD")

	if err := os.WriteFile(filepath.Join(workDir, "app.txt"), []byte("v3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, workDir, "add", ".")
	runGitTest(t, workDir, "commit", "-m", "change v2 -> v3")
	runGitTest(t, workDir, "push", "origin", "main")

	cacheDir := t.TempDir()
	builder := NewLocalExecBuilder(cacheDir, func(_, _ string) string { return bareDir })

	_, err := builder.BuildRevertBranch(context.Background(), RevertCommitRequest{
		Owner:      "acme",
		Repo:       "app",
		BaseBranch: "main",
		CommitSHA:  commit1,
		PRNumber:   9,
	})
	if !errors.Is(err, domain.ErrMergeConflict) {
		t.Fatalf("expected domain.ErrMergeConflict on conflicting revert, got %v", err)
	}

	// Ensure remote branch was NOT pushed and local cache repo has no leftover revert state.
	wantBranch := "revert/pr-9-" + commit1[:7]
	if ref := runGitTest(t, bareDir, "for-each-ref", "--format=%(refname)", "refs/heads/"+wantBranch); ref != "" {
		t.Fatalf("conflicting revert should not push branch, found %s", ref)
	}
	repoDir := filepath.Join(cacheDir, sanitizeRepoDir("acme", "app"))
	if _, statErr := os.Stat(filepath.Join(repoDir, ".git", "REVERT_HEAD")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected REVERT_HEAD to be cleaned up, stat err=%v", statErr)
	}
	status := runGitTest(t, repoDir, "status", "--porcelain")
	if status != "" {
		t.Fatalf("expected clean working tree after revert abort, got %q", status)
	}
}

func TestBuildRevertBranch_RejectsInvalidCommitSHA(t *testing.T) {
	bareDir, _ := setupRevertBareRepo(t)
	builder := NewLocalExecBuilder(t.TempDir(), func(_, _ string) string { return bareDir })

	invalidSHAs := []string{
		"",
		"abc123",                // too short (< 7)
		strings.Repeat("a", 65), // too long (> 64)
		"--exec=touch /tmp/pwn",
		"-m",
		"HEAD",
		"deadbeef;echo",
		"zzzzzzz",
		"deadbee\n",
	}
	for _, bad := range invalidSHAs {
		_, err := builder.BuildRevertBranch(context.Background(), RevertCommitRequest{
			Owner:      "acme",
			Repo:       "app",
			BaseBranch: "main",
			CommitSHA:  bad,
			PRNumber:   1,
		})
		if err == nil {
			t.Fatalf("expected invalid commit SHA %q to be rejected", bad)
		}
	}
}
