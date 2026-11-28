package app

import (
	"path/filepath"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/git"
)

// rootOwner is one directory of a workspace: its Root() or one of its
// AllRoots(). Rule 5 gives a worktree to the workspace with the innermost
// root containing it, the same rule as journal cwd matching.
type rootOwner struct {
	id   data.WorkspaceID
	root string
}

// rootOwners snapshots every workspace's directories on the UI thread, raw;
// the pass normalises them, since that touches the file system.
func (a *App) rootOwners() []rootOwner {
	var owners []rootOwner
	for _, ws := range a.allWorkspaces {
		if ws == nil {
			continue
		}
		id := ws.ID()
		for _, root := range append(ws.AllRoots(), ws.Root()) {
			if root != "" {
				owners = append(owners, rootOwner{id: id, root: root})
			}
		}
	}
	return owners
}

func normalizeOwners(raw []rootOwner) []rootOwner {
	owners := make([]rootOwner, 0, len(raw))
	for _, o := range raw {
		owners = append(owners, rootOwner{id: o.id, root: data.NormalizePath(o.root)})
	}
	return owners
}

// ownerOf is the workspace whose root is the longest one containing path,
// or "" when none does. pathWithin compares whole components, so ws-1 never
// claims ws-12.
func ownerOf(owners []rootOwner, path string) data.WorkspaceID {
	best, owner := "", data.WorkspaceID("")
	for _, o := range owners {
		if len(o.root) > len(best) && pathWithin(o.root, path) {
			best, owner = o.root, o.id
		}
	}
	return owner
}

// worktreeCheckouts is rule 5's input for one workspace repo: every branch
// checked out in a worktree of the repo that self owns, except the workspace
// branch, which rule 1 already covers. Detached worktrees have no branch and
// are skipped. The repo's own worktree on another branch is "checked out".
func worktreeCheckouts(r mrRepo, self data.WorkspaceID, worktrees []git.Worktree, owners []rootOwner, pushed func(string) bool) []git.Checkout {
	ownDir := data.NormalizePath(r.dir)
	var out []git.Checkout
	for _, wt := range worktrees {
		if wt.Branch == "" || wt.Branch == r.branch {
			continue
		}
		path := data.NormalizePath(wt.Path)
		if ownerOf(owners, path) != self {
			continue
		}
		label := git.WorktreeLabel(filepath.Base(path))
		if path == ownDir {
			label = git.CheckedOutLabel
		}
		out = append(out, git.Checkout{Branch: wt.Branch, Label: label, FallbackLookup: pushed(wt.Branch)})
	}
	return out
}
