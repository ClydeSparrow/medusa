// Package repoindex finds the source repos directly under a set of roots and
// ranks them by how often the user has built workspaces from them. It reads
// the filesystem and runs git, so callers run it inside a tea.Cmd.
package repoindex

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/git"
)

// Repo is one source repo offered in the checklist.
type Repo struct {
	Path  string // absolute path, as discovered under its root
	Label string // "<root basename>/<repo basename>", e.g. services/offer
	Uses  int    // workspaces and recents that included this repo
}

// Discover returns every git repo exactly one level under each root. A
// directory counts only when its .git is a directory: a .git file marks a
// worktree (or submodule), which cannot be a workspace source, and a plain
// directory inside some outer repo has no .git at all. Hidden directories are
// skipped.
func Discover(roots []string) []Repo {
	var repos []Repo
	seen := map[string]bool{}
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			path := filepath.Join(root, entry.Name())
			if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || seen[path] || !isSourceRepo(path) {
				continue
			}
			seen[path] = true
			repos = append(repos, Repo{Path: path, Label: filepath.Base(root) + "/" + entry.Name()})
		}
	}
	return repos
}

func isSourceRepo(path string) bool {
	info, err := os.Stat(filepath.Join(path, ".git"))
	if err != nil || !info.IsDir() {
		return false
	}
	return !git.IsWorktree(path) && git.IsGitRepository(path)
}

// CountUsage counts, per normalized repo path, how many of the given repo
// sets include it. Callers pass one set per registry workspace (archived
// included) plus one per recents entry.
func CountUsage(repoSets [][]string) map[string]int {
	counts := map[string]int{}
	for _, set := range repoSets {
		inSet := map[string]bool{}
		for _, path := range set {
			key := data.NormalizePath(path)
			if !inSet[key] {
				inSet[key] = true
				counts[key]++
			}
		}
	}
	return counts
}

// Rank fills each repo's Uses from counts and sorts by uses (most first), then
// by label.
func Rank(repos []Repo, counts map[string]int) []Repo {
	ranked := make([]Repo, len(repos))
	for i, r := range repos {
		r.Uses = counts[data.NormalizePath(r.Path)]
		ranked[i] = r
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].Uses != ranked[j].Uses {
			return ranked[i].Uses > ranked[j].Uses
		}
		return ranked[i].Label < ranked[j].Label
	})
	return ranked
}

// Scan discovers and ranks in one call, for use inside a tea.Cmd.
func Scan(roots []string, repoSets [][]string) []Repo {
	return Rank(Discover(roots), CountUsage(repoSets))
}
