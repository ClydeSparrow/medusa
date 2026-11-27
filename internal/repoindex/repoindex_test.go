package repoindex

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func gitInit(t *testing.T, dir string) {
	t.Helper()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init %s: %v %s", dir, err, out)
	}
}

// Breaks if discovery offers a plain directory, a worktree (a .git file) or a
// hidden directory as a workspace source, or labels repos without their root.
func TestShouldDiscoverOnlySourceReposOneLevelDown(t *testing.T) {
	root := filepath.Join(t.TempDir(), "services")
	gitInit(t, filepath.Join(root, "offer"))
	gitInit(t, filepath.Join(root, ".hidden"))
	if err := os.MkdirAll(filepath.Join(root, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	worktree := filepath.Join(root, "offer-wt")
	if err := os.MkdirAll(worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktree, ".git"), []byte("gitdir: /elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitInit(t, filepath.Join(root, "offer", "nested"))

	repos := Discover([]string{root})

	expectedOutput := []Repo{{Path: filepath.Join(root, "offer"), Label: "services/offer"}}
	if !reflect.DeepEqual(repos, expectedOutput) {
		t.Fatalf("Discover = %+v, want %+v", repos, expectedOutput)
	}
}

// Breaks if a repo used twice in one workspace counts twice, or if ranking
// stops putting the most used repo first with ties broken by label.
func TestShouldRankByUsageThenLabel(t *testing.T) {
	repos := []Repo{
		{Path: "/p/services/zeta", Label: "services/zeta"},
		{Path: "/p/services/alpha", Label: "services/alpha"},
		{Path: "/p/frontends/product", Label: "frontends/product"},
	}
	counts := CountUsage([][]string{
		{"/p/frontends/product", "/p/frontends/product"},
		{"/p/services/zeta"},
		{"/p/services/zeta", "/p/frontends/product"},
	})

	ranked := Rank(repos, counts)

	expectedOutput := []Repo{
		{Path: "/p/frontends/product", Label: "frontends/product", Uses: 2},
		{Path: "/p/services/zeta", Label: "services/zeta", Uses: 2},
		{Path: "/p/services/alpha", Label: "services/alpha", Uses: 0},
	}
	if !reflect.DeepEqual(ranked, expectedOutput) {
		t.Fatalf("Rank = %+v, want %+v", ranked, expectedOutput)
	}
}
