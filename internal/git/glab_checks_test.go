package git

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The fixtures under testdata/glab were captured from glab 1.102.0 against a
// real MR and scrubbed of names and URLs.
func readGlabFixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "glab", name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// stubGlabRunner answers each glab subcommand ("mr list", "ci get", ...) with
// canned output or an error.
type glabAnswer struct {
	out []byte
	err error
}

func stubGlabRunner(t *testing.T, answers map[string]glabAnswer) {
	t.Helper()
	original := runGlab
	runGlab = func(_ string, args []string) ([]byte, error) {
		answer, ok := answers[args[0]+" "+args[1]]
		if !ok {
			t.Fatalf("unexpected glab call %v", args)
		}
		return answer.out, answer.err
	}
	t.Cleanup(func() { runGlab = original })
}

// Breaks if any arg builder passes a flag the installed glab does not know.
// The stubbed runner cannot catch that, and a wrong flag shipped once.
func TestShouldBuildGlabCheckArgsKnownToGlab(t *testing.T) {
	bin, err := exec.LookPath("glab")
	if err != nil {
		t.Skip("glab not installed")
	}
	for _, args := range [][]string{
		glabOpenMRArgs("feature"),
		glabPipelineArgs("feature"),
		glabThreadsArgs(1834),
		glabTraceArgs(42, "feature"),
	} {
		out, err := exec.Command(bin, args[0], args[1], "--help").CombinedOutput()
		if err != nil {
			t.Fatalf("glab %s %s --help: %v\n%s", args[0], args[1], err, out)
		}
		for _, arg := range args[2:] {
			flag, _, _ := strings.Cut(arg, "=")
			if strings.HasPrefix(flag, "--") && !strings.Contains(string(out), flag) {
				t.Errorf("glab %s %s --help does not mention %s", args[0], args[1], flag)
			}
		}
	}
}

// Breaks if the JSON shapes medusa reads drift from what glab prints.
func TestShouldParseCapturedGlabOutput(t *testing.T) {
	mr, err := ParseOpenMR(readGlabFixture(t, "mr_list.json"))
	if err != nil || mr == nil || mr.IID != 1834 || mr.Title == "" || !strings.HasSuffix(mr.WebURL, "/1834") {
		t.Fatalf("mr = %+v, err = %v", mr, err)
	}

	pipeline, err := ParsePipeline(readGlabFixture(t, "ci_get.json"))
	if err != nil || pipeline.ID != 98123 || PipelineState(pipeline) != CheckPassed || len(pipeline.Jobs) != 4 {
		t.Fatalf("pipeline = %+v, err = %v", pipeline, err)
	}
	failed := pipeline.Jobs[3]
	if failed.Name != "sonarscanner" || !failed.Failed() || !failed.AllowFailure || failed.Duration < 60 {
		t.Fatalf("failed job = %+v", failed)
	}

	threads, err := ParseUnresolvedThreads(readGlabFixture(t, "mr_view_unresolved.json"))
	if err != nil || len(threads) != 2 {
		t.Fatalf("threads = %+v, err = %v", threads, err)
	}
	if threads[0].Author() != "reviewer-b" || threads[0].Location() != "pkg/retry/budget_test.py:320" ||
		threads[0].FirstLine() != "Change this argument; the function expects a different type" {
		t.Fatalf("thread 0 = author %q at %q: %q", threads[0].Author(), threads[0].Location(), threads[0].FirstLine())
	}
}

// Breaks if the job log reaches the agent with terminal escapes, carriage
// returns, GitLab timestamps or section markers, or untrimmed.
func TestShouldCleanJobTraceTail(t *testing.T) {
	tail := TraceTail(string(readGlabFixture(t, "ci_trace.txt")), 3)

	expectedOutput := "15:59:15.114 INFO  Total time: 33.233s\n" +
		"Cleaning up project directory and file based variables\n" +
		"ERROR: Job failed: exit code 3"
	if tail != expectedOutput {
		t.Fatalf("tail = %q, want %q", tail, expectedOutput)
	}
}

// Breaks if a multi-repo row hides a failure or a failed lookup behind a
// greener repo, or shows something for a workspace with no MR at all.
func TestShouldPickWorstStateAcrossRepos(t *testing.T) {
	cases := []struct {
		name           string
		states         []CheckState
		expectedOutput CheckState
		expectedCount  int
	}{
		{"failure beats unknown", []CheckState{CheckPassed, CheckUnknown, CheckFailed}, CheckFailed, 3},
		{"unknown beats green", []CheckState{CheckPassed, CheckUnknown}, CheckUnknown, 2},
		{"running beats green", []CheckState{CheckPassed, CheckRunning, CheckNoMR}, CheckRunning, 2},
		{"no MR anywhere shows nothing", []CheckState{CheckNoMR, CheckNoMR}, CheckNoMR, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repos := make([]RepoChecks, len(tc.states))
			for i, s := range tc.states {
				repos[i] = RepoChecks{State: s}
			}
			worst, count, ok := WorstChecks(repos)
			if worst.State != tc.expectedOutput || count != tc.expectedCount || ok != (tc.expectedCount > 0) {
				t.Fatalf("worst=%v count=%d ok=%v", worst.State, count, ok)
			}
		})
	}
}

// Breaks if a failed glab call reads as anything but unknown (a stale or
// default green), or if an MR whose pipeline does not exist yet reads as a
// failed lookup.
func TestShouldReportFailedGlabCallAsUnknown(t *testing.T) {
	mrList := glabAnswer{out: readGlabFixture(t, "mr_list.json")}
	cases := []struct {
		name           string
		answers        map[string]glabAnswer
		expectedOutput CheckState
	}{
		{"mr list fails", map[string]glabAnswer{"mr list": {err: errors.New("401 Unauthorized")}}, CheckUnknown},
		{"ci get fails", map[string]glabAnswer{"mr list": mrList, "ci get": {err: errors.New("timeout")}}, CheckUnknown},
		{"no pipeline yet", map[string]glabAnswer{"mr list": mrList, "ci get": {err: errors.New("exit status 1: No pipeline found.")}}, CheckNoPipeline},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stubGlabRunner(t, tc.answers)
			rc := FetchRepoChecks("repo", t.TempDir(), "feature", false)
			if rc.State != tc.expectedOutput || (rc.State == CheckUnknown) != (rc.Err != nil) {
				t.Fatalf("state=%v err=%v, want %v", rc.State, rc.Err, tc.expectedOutput)
			}
		})
	}
}
