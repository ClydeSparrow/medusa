package git

import (
	"strings"
)

// Worktree is one entry of `git worktree list --porcelain`. Branch is empty
// for a detached HEAD or a bare repo.
type Worktree struct {
	Path   string
	Branch string
}

const (
	porcelainWorktreePrefix = "worktree "
	porcelainBranchPrefix   = "branch "
	localBranchRefPrefix    = "refs/heads/"
)

// ListWorktrees lists every worktree of the repo that dir belongs to. Any
// worktree of the repo gives the same list.
func ListWorktrees(dir string) ([]Worktree, error) {
	out, err := RunGit(dir, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	return ParseWorktreeList(out), nil
}

// ParseWorktreeList reads porcelain output: one block per worktree, opened
// by its "worktree <path>" line.
func ParseWorktreeList(out string) []Worktree {
	var worktrees []Worktree
	for _, line := range strings.Split(out, "\n") {
		if path, ok := strings.CutPrefix(line, porcelainWorktreePrefix); ok {
			worktrees = append(worktrees, Worktree{Path: path})
			continue
		}
		ref, ok := strings.CutPrefix(line, porcelainBranchPrefix)
		if ok && len(worktrees) > 0 {
			worktrees[len(worktrees)-1].Branch = strings.TrimPrefix(ref, localBranchRefPrefix)
		}
	}
	return worktrees
}
