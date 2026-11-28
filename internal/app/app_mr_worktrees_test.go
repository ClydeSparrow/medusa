package app

import (
	"strings"
	"testing"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/git"
)

// checkoutSummary renders rule 5's input as "branch:label" pairs.
func checkoutSummary(checkouts []git.Checkout) string {
	parts := make([]string, 0, len(checkouts))
	for _, co := range checkouts {
		parts = append(parts, co.Branch+":"+co.Label)
	}
	return strings.Join(parts, " ")
}

// Breaks if rule 5 claims a worktree outside the workspace directory (a
// sibling ws-12 for ws-1, or one inside a nested workspace), takes a
// detached worktree, repeats the workspace branch, or misnames the own
// worktree checked out on another branch.
func TestShouldClaimWorktreesInsideTheWorkspaceDirectory(t *testing.T) {
	owners := []rootOwner{
		{id: "ws-1", root: "/w/ws-1"}, {id: "ws-1", root: "/w/ws-1/repo"},
		{id: "ws-12", root: "/w/ws-12"}, {id: "nested", root: "/w/ws-1/nested"},
	}
	repo := mrRepo{name: "repo", dir: "/w/ws-1/repo", branch: "ws-1"}
	cases := []struct {
		name           string
		worktree       git.Worktree
		expectedOutput string
	}{
		{"extra worktree under the root", git.Worktree{Path: "/w/ws-1/repo-fixes", Branch: "fix"}, "fix:worktree repo-fixes"},
		{"own worktree on another branch", git.Worktree{Path: "/w/ws-1/repo", Branch: "other"}, "other:checked out"},
		{"own worktree on the workspace branch", git.Worktree{Path: "/w/ws-1/repo", Branch: "ws-1"}, ""},
		{"sibling with a longer name", git.Worktree{Path: "/w/ws-12/repo", Branch: "b12"}, ""},
		{"inside a nested workspace", git.Worktree{Path: "/w/ws-1/nested/repo", Branch: "n"}, ""},
		{"detached", git.Worktree{Path: "/w/ws-1/repo-detached"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pushed := func(string) bool { return false }
			got := checkoutSummary(worktreeCheckouts(repo, "ws-1", []git.Worktree{tc.worktree}, owners, pushed))
			if got != tc.expectedOutput {
				t.Fatalf("got %q, want %q", got, tc.expectedOutput)
			}
		})
	}
}

// Breaks if the owner list leaves out Root() or AllRoots(): the umbrella
// directory of a multi-repo workspace is where agents add worktrees.
func TestShouldOwnBothTheUmbrellaAndEachRepoRoot(t *testing.T) {
	ws := &data.Workspace{
		Name:      "multi",
		Repos:     []data.RepoRef{{Name: "a"}, {Name: "b"}},
		Worktrees: []data.WorktreeRef{{Root: "/w/multi/a"}, {Root: "/w/multi/b"}},
	}
	a := &App{allWorkspaces: []*data.Workspace{ws}}

	var roots []string
	for _, o := range a.rootOwners() {
		roots = append(roots, o.root)
	}

	expectedOutput := "/w/multi/a /w/multi/b /w/multi"
	if got := strings.Join(roots, " "); got != expectedOutput {
		t.Fatalf("got %q, want %q", got, expectedOutput)
	}
}
