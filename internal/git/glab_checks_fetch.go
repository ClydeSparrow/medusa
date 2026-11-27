package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// glabChecksTimeout bounds each MR/CI call. A poll runs several per workspace
// in sequence, and a hung glab must not stall the pass.
const glabChecksTimeout = 15 * time.Second

// glabNoPipelineText is what `glab ci get` prints (exit 1) for an MR whose
// pipeline does not exist yet. It is not a failure, so it must not show `?`.
const glabNoPipelineText = "No pipeline found"

// runGlab runs glab in dir and returns stdout; a variable so tests can feed
// captured output without a real glab or GitLab.
var runGlab = execGlab

// GlabAvailable reports whether the glab CLI is on $PATH.
func GlabAvailable() bool {
	_, err := lookGlab("glab")
	return err == nil
}

func execGlab(dir string, args []string) ([]byte, error) {
	bin, err := lookGlab("glab")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), glabChecksTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = filteredGitEnv()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("glab %s %s: %w: %s", args[0], args[1], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// The arg builders are the one place each command line is built, so the
// test that checks them against the real `glab <cmd> --help` covers what runs.

func glabOpenMRArgs(branch string) []string {
	return []string{"mr", "list", "--source-branch=" + branch, "--output=json"}
}

func glabPipelineArgs(branch string) []string {
	return []string{"ci", "get", "--branch=" + branch, "--with-job-details", "--output=json"}
}

func glabThreadsArgs(iid int) []string {
	return []string{"mr", "view", strconv.Itoa(iid), "--unresolved", "--output=json"}
}

func glabTraceArgs(jobID int, branch string) []string {
	return []string{"ci", "trace", strconv.Itoa(jobID), "--branch=" + branch}
}

// HasUpstream reports whether branch was ever pushed with tracking. A branch
// without one cannot have an MR worth polling for.
func HasUpstream(repoPath, branch string) bool {
	remote, err := RunGit(repoPath, "config", "--get", "branch."+branch+".remote")
	return err == nil && remote != ""
}

// FetchRepoChecks looks up the open MR for branch and its pipeline, plus the
// unresolved threads when withThreads is set. Any glab failure yields
// CheckUnknown with Err set: the badge then shows `?`, never an older green.
func FetchRepoChecks(repo, dir, branch string, withThreads bool) RepoChecks {
	rc := RepoChecks{Repo: repo, Dir: dir, Branch: branch}
	out, err := runGlab(dir, glabOpenMRArgs(branch))
	if err == nil {
		rc.MR, err = ParseOpenMR(out)
	}
	if err != nil {
		return rc.failed(err)
	}
	if rc.MR == nil {
		return rc
	}
	if err := rc.loadPipeline(); err != nil {
		return rc.failed(err)
	}
	if withThreads {
		if err := rc.loadThreads(); err != nil {
			return rc.failed(err)
		}
	}
	return rc
}

func (rc RepoChecks) failed(err error) RepoChecks {
	rc.State, rc.Err = CheckUnknown, err
	return rc
}

func (rc *RepoChecks) loadPipeline() error {
	out, err := runGlab(rc.Dir, glabPipelineArgs(rc.Branch))
	if err != nil && strings.Contains(err.Error(), glabNoPipelineText) {
		rc.State = CheckNoPipeline
		return nil
	}
	if err == nil {
		rc.Pipeline, err = ParsePipeline(out)
	}
	if err != nil {
		return err
	}
	rc.State = PipelineState(rc.Pipeline)
	return nil
}

func (rc *RepoChecks) loadThreads() error {
	out, err := runGlab(rc.Dir, glabThreadsArgs(rc.MR.IID))
	if err != nil {
		return err
	}
	rc.Threads, err = ParseUnresolvedThreads(out)
	rc.ThreadsLoaded = err == nil
	return err
}

// FetchJobTrace returns the last maxLines lines of a job's log, cleaned of
// terminal escapes and GitLab's timestamp and section markers.
func FetchJobTrace(dir, branch string, jobID, maxLines int) (string, error) {
	if jobID == 0 {
		return "", errors.New("no job selected")
	}
	out, err := runGlab(dir, glabTraceArgs(jobID, branch))
	if err != nil {
		return "", err
	}
	return TraceTail(string(out), maxLines), nil
}
