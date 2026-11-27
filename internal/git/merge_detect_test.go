package git

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// repoWithOrigin creates a repo whose "origin" is a local bare repo, with main
// already pushed. It returns the work tree and the bare origin.
func repoWithOrigin(t *testing.T) (work, origin string) {
	t.Helper()
	origin = t.TempDir()
	runGit(t, origin, "init", "--bare", "-b", "main")
	work = initRepo(t)
	runGit(t, work, "remote", "add", "origin", origin)
	runGit(t, work, "push", "-u", "origin", "main")
	return work, origin
}

// commitFile commits content under name. The message matters: two commits with
// the same tree, parent, identity and second-granularity timestamp hash to the
// same object, which would silently make a "squash" the very commit it is
// supposed to replace.
func commitFile(t *testing.T, repo, name, content, message string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	runGit(t, repo, "add", name)
	runGit(t, repo, "commit", "-m", message)
}

// stubGlabMissing makes the confirmation step behave as it does on a machine
// without glab installed.
func stubGlabMissing(t *testing.T) {
	t.Helper()
	original := lookGlab
	lookGlab = func(string) (string, error) { return "", errors.New("executable file not found in $PATH") }
	t.Cleanup(func() { lookGlab = original })
}

// stubGlab installs a fake glab that returns the given `mr list` output.
func stubGlab(t *testing.T, output string, runErr error) {
	t.Helper()
	originalLook, originalRun := lookGlab, runGlabMRList
	lookGlab = func(string) (string, error) { return "/usr/local/bin/glab", nil }
	runGlabMRList = func(string, string, string) (string, error) { return output, runErr }
	t.Cleanup(func() {
		lookGlab = originalLook
		runGlabMRList = originalRun
	})
}

// A brand-new workspace branch sits on the base tip with no commits of its
// own. It is an ancestor of the base — a commit is its own ancestor — so the
// bare ancestor test reports every fresh workspace as merged.
func TestDetectMerged_FreshBranchWithNoCommitsIsNotMerged(t *testing.T) {
	skipIfNoGit(t)
	stubGlabMissing(t)
	repo := initRepo(t)
	runGit(t, repo, "checkout", "-b", "feature")

	check, err := DetectMerged(repo, "feature", "main")
	if err != nil {
		t.Fatalf("DetectMerged: %v", err)
	}
	if check.Merged {
		t.Fatalf("fresh branch reported as merged: %q", check.Reason)
	}

	// The base moving on is the harder case: the branch tip is now a plain
	// ancestor of main, and it is the *first* parent of the merge commit that
	// advanced it — which is exactly why only later parents may match.
	runGit(t, repo, "checkout", "main")
	runGit(t, repo, "checkout", "-b", "other")
	commitFile(t, repo, "other.txt", "work", "add other")
	runGit(t, repo, "checkout", "main")
	runGit(t, repo, "merge", "--no-ff", "-m", "merge other", "other")

	check, err = DetectMerged(repo, "feature", "main")
	if err != nil {
		t.Fatalf("DetectMerged after the base advanced: %v", err)
	}
	if check.Merged {
		t.Fatalf("fresh branch reported as merged once the base advanced: %q", check.Reason)
	}
}

func TestDetectMerged_MergeCommitNamingTheBranchTipIsDetected(t *testing.T) {
	skipIfNoGit(t)
	repo := initRepo(t)
	runGit(t, repo, "checkout", "-b", "feature")
	commitFile(t, repo, "feature.txt", "work", "add feature")
	runGit(t, repo, "checkout", "main")
	runGit(t, repo, "merge", "--no-ff", "-m", "merge feature", "feature")

	check, err := DetectMerged(repo, "feature", "main")
	if err != nil {
		t.Fatalf("DetectMerged: %v", err)
	}
	if !check.Merged {
		t.Fatalf("merged branch reported as unmerged (reason %q)", check.Reason)
	}
	if check.Reason == "" {
		t.Fatal("merged result carries no reason")
	}
}

func TestDetectMerged_SquashMergeIsDetectedByGoneUpstream(t *testing.T) {
	skipIfNoGit(t)
	stubGlabMissing(t)
	repo, origin := repoWithOrigin(t)

	runGit(t, repo, "checkout", "-b", "feature")
	commitFile(t, repo, "feature.txt", "work", "add feature")
	runGit(t, repo, "push", "-u", "origin", "feature")

	// GitLab's squash merge lands an equivalent commit on main, so the branch
	// tip never becomes an ancestor of it, then it deletes the source branch
	// server-side — only a pruning fetch notices.
	runGit(t, repo, "checkout", "main")
	commitFile(t, repo, "feature.txt", "work", "squash feature")
	runGit(t, repo, "push", "origin", "main")
	runGit(t, origin, "update-ref", "-d", "refs/heads/feature")

	if err := FetchForMergeCheck(repo); err != nil {
		t.Fatalf("FetchForMergeCheck: %v", err)
	}

	check, err := DetectMerged(repo, "feature", "main")
	if err != nil {
		t.Fatalf("DetectMerged: %v", err)
	}
	if !check.Merged {
		t.Fatalf("squash-merged branch reported as unmerged (reason %q)", check.Reason)
	}
}

func TestDetectMerged_OpenBranchWithUpstreamIsNotMerged(t *testing.T) {
	skipIfNoGit(t)
	stubGlabMissing(t)
	repo, _ := repoWithOrigin(t)

	runGit(t, repo, "checkout", "-b", "feature")
	commitFile(t, repo, "feature.txt", "work", "add feature")
	runGit(t, repo, "push", "-u", "origin", "feature")

	check, err := DetectMerged(repo, "feature", "main")
	if err != nil {
		t.Fatalf("DetectMerged: %v", err)
	}
	if check.Merged {
		t.Fatalf("open branch reported as merged: %q", check.Reason)
	}
}

// A branch that was never pushed has no upstream to lose, so the gone-upstream
// signal must stay silent for it.
func TestDetectMerged_NeverPushedBranchIsNotMerged(t *testing.T) {
	skipIfNoGit(t)
	stubGlabMissing(t)
	repo := initRepo(t)
	runGit(t, repo, "checkout", "-b", "feature")
	commitFile(t, repo, "feature.txt", "work", "add feature")

	check, err := DetectMerged(repo, "feature", "main")
	if err != nil {
		t.Fatalf("DetectMerged: %v", err)
	}
	if check.Merged {
		t.Fatalf("unpushed branch reported as merged: %q", check.Reason)
	}
}

func TestDetectMerged_GlabConfirmsTheMergedMR(t *testing.T) {
	skipIfNoGit(t)
	stubGlab(t, "!1638\tAdd the thing\tfeature\n", nil)
	repo := deletedUpstreamRepo(t)

	check, err := DetectMerged(repo, "feature", "main")
	if err != nil {
		t.Fatalf("DetectMerged: %v", err)
	}
	if !check.Merged {
		t.Fatalf("confirmed merge reported as unmerged (reason %q)", check.Reason)
	}
	if want := "!1638"; !strings.Contains(check.Reason, want) {
		t.Fatalf("reason %q does not mention %s", check.Reason, want)
	}
}

// glab answering "no merged MR" is believed: the branch is gone for some other
// reason.
func TestDetectMerged_GlabWithoutMergedMRWithholdsTheVerdict(t *testing.T) {
	skipIfNoGit(t)
	stubGlab(t, "", nil)
	repo := deletedUpstreamRepo(t)

	check, err := DetectMerged(repo, "feature", "main")
	if err != nil {
		t.Fatalf("DetectMerged: %v", err)
	}
	if check.Merged {
		t.Fatalf("unconfirmed branch reported as merged: %q", check.Reason)
	}
}

// An installed glab that fails must not produce a merged verdict from the
// heuristic alone; the next poll retries.
func TestDetectMerged_GlabFailureWithholdsTheVerdict(t *testing.T) {
	skipIfNoGit(t)
	stubGlab(t, "", errors.New("401 unauthorized"))
	repo := deletedUpstreamRepo(t)

	check, err := DetectMerged(repo, "feature", "main")
	if err != nil {
		t.Fatalf("DetectMerged: %v", err)
	}
	if check.Merged {
		t.Fatalf("glab failure reported as merged: %q", check.Reason)
	}
	if !strings.Contains(check.Reason, "glab") || !strings.Contains(check.Reason, "failed") {
		t.Fatalf("reason %q does not say the glab check failed", check.Reason)
	}
}

// Without glab installed the heuristic stands.
func TestDetectMerged_MissingGlabKeepsTheHeuristic(t *testing.T) {
	skipIfNoGit(t)
	stubGlabMissing(t)
	repo := deletedUpstreamRepo(t)

	check, err := DetectMerged(repo, "feature", "main")
	if err != nil {
		t.Fatalf("DetectMerged: %v", err)
	}
	if !check.Merged {
		t.Fatalf("heuristic dropped without glab (reason %q)", check.Reason)
	}
}

// Every stubbed glab test passes whatever flags we send, which is how
// `--state=merged` (not a glab flag) shipped. Check the real command line
// against the installed glab's own help.
func TestGlabMRListArgs_AreKnownToGlab(t *testing.T) {
	bin, err := exec.LookPath("glab")
	if err != nil {
		t.Skip("glab not installed")
	}
	out, err := exec.Command(bin, "mr", "list", "--help").CombinedOutput()
	if err != nil {
		t.Fatalf("glab mr list --help: %v\n%s", err, out)
	}
	help := string(out)

	for _, arg := range glabMRListArgs("feature") {
		if !strings.HasPrefix(arg, "--") {
			continue
		}
		flag, _, _ := strings.Cut(arg, "=")
		if !strings.Contains(help, flag) {
			t.Errorf("glab mr list --help does not mention %s", flag)
		}
	}
}

func TestFetchForMergeCheck_SkipsAFreshRepo(t *testing.T) {
	skipIfNoGit(t)
	repo, origin := repoWithOrigin(t)
	runGit(t, repo, "checkout", "-b", "feature")
	commitFile(t, repo, "feature.txt", "work", "add feature")
	runGit(t, repo, "push", "-u", "origin", "feature")
	if err := FetchForMergeCheck(repo); err != nil {
		t.Fatalf("first fetch: %v", err)
	}
	runGit(t, origin, "update-ref", "-d", "refs/heads/feature")

	if err := FetchForMergeCheck(repo); err != nil {
		t.Fatalf("throttled fetch: %v", err)
	}

	if _, err := RunGit(repo, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/feature"); err != nil {
		t.Fatal("throttled fetch pruned anyway; the staleness gate is not applied")
	}
}

// deletedUpstreamRepo produces a repo whose feature branch had an upstream that
// has since been deleted and pruned.
func deletedUpstreamRepo(t *testing.T) string {
	t.Helper()
	repo, origin := repoWithOrigin(t)
	runGit(t, repo, "checkout", "-b", "feature")
	commitFile(t, repo, "feature.txt", "work", "add feature")
	runGit(t, repo, "push", "-u", "origin", "feature")
	runGit(t, repo, "checkout", "main")
	commitFile(t, repo, "feature.txt", "work", "squash feature")
	runGit(t, repo, "push", "origin", "main")
	runGit(t, origin, "update-ref", "-d", "refs/heads/feature")
	runGit(t, repo, "fetch", "--prune", "origin")
	return repo
}
