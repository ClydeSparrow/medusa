package git

import (
	"path/filepath"
	"testing"
)

// Breaks if the porcelain parser loses a worktree, keeps refs/heads/ on a
// branch, or gives a detached or bare worktree a branch.
func TestShouldParseWorktreeListPorcelain(t *testing.T) {
	out := `worktree /repo
bare

worktree /ws/baseimages
HEAD 1111111111111111111111111111111111111111
branch refs/heads/ai-utils-review-method

worktree /ws/baseimages-fixes
HEAD 2222222222222222222222222222222222222222
branch refs/heads/ai/review-1-hardening
locked

worktree /ws/baseimages-detached
HEAD 3333333333333333333333333333333333333333
detached
`
	got := ParseWorktreeList(out)

	expectedOutput := []Worktree{
		{Path: "/repo"},
		{Path: "/ws/baseimages", Branch: "ai-utils-review-method"},
		{Path: "/ws/baseimages-fixes", Branch: "ai/review-1-hardening"},
		{Path: "/ws/baseimages-detached"},
	}
	if len(got) != len(expectedOutput) {
		t.Fatalf("got %+v, want %+v", got, expectedOutput)
	}
	for i := range got {
		if got[i] != expectedOutput[i] {
			t.Fatalf("entry %d: got %+v, want %+v", i, got[i], expectedOutput[i])
		}
	}
}

// Breaks if ListWorktrees stops running the real git command or misreads
// what this git version prints: two extra worktrees, one on a branch with a
// slash and one detached.
func TestShouldListWorktreesOfARealRepo(t *testing.T) {
	skipIfNoGit(t)
	repo := initRepo(t)
	ws := t.TempDir()
	runGit(t, repo, "worktree", "add", "-b", "ai/review-1-hardening", filepath.Join(ws, "fixes"))
	runGit(t, repo, "worktree", "add", "--detach", filepath.Join(ws, "detached"))

	got, err := ListWorktrees(filepath.Join(ws, "fixes"))
	if err != nil {
		t.Fatal(err)
	}

	branches := map[string]string{}
	for _, wt := range got {
		branches[filepath.Base(wt.Path)] = wt.Branch
	}
	expectedOutput := map[string]string{filepath.Base(repo): "main", "fixes": "ai/review-1-hardening", "detached": ""}
	if len(branches) != len(expectedOutput) {
		t.Fatalf("got %v, want %v", branches, expectedOutput)
	}
	for dir, branch := range expectedOutput {
		if b, ok := branches[dir]; !ok || b != branch {
			t.Fatalf("got %v, want %v", branches, expectedOutput)
		}
	}
}
