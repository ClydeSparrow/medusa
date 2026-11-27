package git

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// MergeCheck is the result of one detection pass.
type MergeCheck struct {
	Merged bool
	Reason string
}

// glabTimeout bounds the merge-request lookup. It is the only network call in
// a detection pass, and a poll must never hang on a slow or hung glab.
const glabTimeout = 5 * time.Second

// lookGlab resolves the glab CLI; a variable so tests can stub $PATH lookups.
var lookGlab = exec.LookPath

// runGlabMRList lists merged MRs for a source branch; a variable so tests can
// drive the confirmation path without a real glab binary.
var runGlabMRList = glabMRList

// mrRefPattern matches the "!1638" reference glab prints for each MR.
var mrRefPattern = regexp.MustCompile(`![0-9]+`)

// mergeCommitScanLimit caps how many merge commits of the target are examined
// for a parent matching the branch tip. Deep enough for any recent merge,
// bounded so an old repo cannot turn a poll into a full history walk.
const mergeCommitScanLimit = 200

// DetectMerged reports whether branch has been merged into base in repoPath.
// The caller is expected to have fetched already (see FetchForMergeCheck).
//
// Two signals are checked, and neither is the bare ancestor test. "branch is an
// ancestor of target" is true for a branch that never had a commit of its own:
// a fresh workspace branch sits on the base tip, and a commit is its own
// ancestor, so trusting it alone reports every brand-new workspace as merged.
// Topology cannot separate that case from a fast-forward merge whose target has
// since advanced, so the first signal is narrowed to what it can actually
// prove: a merge commit in the target naming this exact branch tip as a
// non-first parent. That is the classic merge-commit workflow.
//
// The tradeoff: squash merges (which rewrite the commit, so the tip is never in
// the target) and fast-forward merges (which leave no merge commit) are not
// caught here at all. Both are caught instead by the second signal — the branch
// losing the upstream it once had, optionally confirmed against the merged MR.
// GitLab MRs squash by default, so that is the path they take.
func DetectMerged(repoPath, branch, base string) (MergeCheck, error) {
	if branch == "" || base == "" {
		return MergeCheck{}, fmt.Errorf("git: merge check needs a branch and a base (got %q, %q)", branch, base)
	}
	if err := ValidateRef(repoPath, branch); err != nil {
		return MergeCheck{}, fmt.Errorf("git: branch %q not found in %s: %w", branch, repoPath, err)
	}

	if target := mergeTarget(repoPath, base); target != "" {
		if check := detectMergeCommit(repoPath, branch, target); check.Merged {
			return check, nil
		}
	}

	return detectUpstreamGone(repoPath, branch)
}

// detectMergeCommit looks for a merge commit in target whose merged head is
// exactly branch's tip. A git failure anywhere just means the signal did not
// fire — the upstream-gone check still gets its turn.
func detectMergeCommit(repoPath, branch, target string) MergeCheck {
	branchTip, err := RunGit(repoPath, "rev-parse", "--verify", "--quiet", branch+"^{commit}")
	if err != nil || branchTip == "" {
		return MergeCheck{}
	}
	targetTip, err := RunGit(repoPath, "rev-parse", "--verify", "--quiet", target+"^{commit}")
	if err != nil || targetTip == "" {
		return MergeCheck{}
	}
	// A branch sitting on the target tip has nothing of its own to have merged.
	if branchTip == targetTip {
		return MergeCheck{}
	}
	if _, err := RunGit(repoPath, "merge-base", "--is-ancestor", branch, target); err != nil {
		return MergeCheck{}
	}

	out, err := RunGit(repoPath, "rev-list", "--min-parents=2", "--parents",
		"-n", strconv.Itoa(mergeCommitScanLimit), target)
	if err != nil {
		return MergeCheck{}
	}
	if sha := mergeCommitFor(out, branchTip); sha != "" {
		return MergeCheck{Merged: true, Reason: "merged into " + target + " by " + shortSHA(sha)}
	}
	return MergeCheck{}
}

// mergeCommitFor scans `rev-list --parents` output for a merge commit that has
// tip as a parent other than its first. The first parent is the target's own
// history — the very commit a fresh branch is likely to be sitting on — so
// matching it would resurrect the false positive this check exists to avoid.
func mergeCommitFor(revListOutput, tip string) string {
	for _, line := range strings.Split(revListOutput, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		for _, parent := range fields[2:] {
			if parent == tip {
				return fields[0]
			}
		}
	}
	return ""
}

// shortSHA abbreviates a commit for a human-readable reason string.
func shortSHA(sha string) string {
	if len(sha) <= 8 {
		return sha
	}
	return sha[:8]
}

// mergeTarget resolves the ref to compare against, preferring the remote-tracking
// branch. Base is sometimes already stored as "origin/main" (see
// GetFreshRemoteBase), so the plain name is tried second rather than first.
func mergeTarget(repoPath, base string) string {
	for _, ref := range []string{"origin/" + base, base} {
		if _, err := RunGit(repoPath, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err == nil {
			return ref
		}
	}
	return ""
}

// detectUpstreamGone treats a branch that once had an upstream and no longer
// has a remote-tracking ref as merged. branch.<name>.remote outlives the remote
// branch's deletion, which is what separates "merged and cleaned up" from
// "never pushed".
func detectUpstreamGone(repoPath, branch string) (MergeCheck, error) {
	remote, err := RunGit(repoPath, "config", "--get", "branch."+branch+".remote")
	if err != nil || remote == "" {
		return MergeCheck{}, nil
	}
	if _, err := RunGit(repoPath, "rev-parse", "--verify", "--quiet", "refs/remotes/"+remote+"/"+branch); err == nil {
		return MergeCheck{}, nil
	}
	return confirmWithGlab(repoPath, branch), nil
}

// confirmWithGlab upgrades the deleted-upstream heuristic to a confirmed merge.
// Without glab installed the heuristic stands on its own. A glab that answers is
// believed either way. A glab that is installed but fails (bad flag, auth,
// timeout) withholds the verdict instead: the heuristic alone is wrong for a
// branch whose upstream name differs from its local name, and the failure is
// worth a retry on the next poll.
func confirmWithGlab(repoPath, branch string) MergeCheck {
	bin, err := lookGlab("glab")
	if err != nil {
		return MergeCheck{Merged: true, Reason: "remote branch deleted (MR merged)"}
	}
	out, err := runGlabMRList(bin, repoPath, branch)
	if err != nil {
		return MergeCheck{Reason: "remote branch deleted but the glab merged-MR check failed: " + err.Error()}
	}
	mr := mrRefPattern.FindString(out)
	if mr == "" {
		return MergeCheck{Reason: "remote branch deleted but no merged MR found"}
	}
	return MergeCheck{Merged: true, Reason: "remote branch deleted (" + mr + " merged)"}
}

// glabMRListArgs is the one place the `glab mr list` command line is built, so
// the test that checks it against `glab mr list --help` covers what runs.
func glabMRListArgs(branch string) []string {
	return []string{"mr", "list", "--source-branch=" + branch, "--merged"}
}

func glabMRList(bin, repoPath, branch string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), glabTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, glabMRListArgs(branch)...)
	cmd.Dir = repoPath
	cmd.Env = filteredGitEnv()

	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// FetchForMergeCheck fetches origin with --prune when FETCH_HEAD is stale. It
// shares FetchIfStale's staleness marker, so a repo is fetched at most once
// every FetchStalenessThreshold no matter which of the two asked for it.
//
// The prune is what makes DetectMerged's upstream-gone signal work: without it
// a deleted remote branch keeps its remote-tracking ref forever. It lives here
// rather than in FetchIfStale because pruning is a mutation that function's
// base-branch callers never asked for.
//
// Network failures are the caller's to ignore — an offline laptop just skips a
// detection cycle.
func FetchForMergeCheck(repoPath string) error {
	if !isFetchStale(repoPath) {
		return nil
	}
	_, err := RunGit(repoPath, "fetch", "--prune", "origin")
	return err
}
