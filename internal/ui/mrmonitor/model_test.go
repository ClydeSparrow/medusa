package mrmonitor

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Skowt/medusa/internal/git"
)

func repo(name string, state git.CheckState) RepoStatus {
	return RepoStatus{Name: name, MRs: []git.RepoChecks{{Repo: name, State: state, MR: &git.MergeRequest{IID: 1}}}}
}

// Breaks if the monitor stops putting failures on top, sorts a workspace by
// anything but its worst repo, or reorders workspaces of the same state away
// from dashboard order.
func TestShouldSortWorkspacesByWorstRepoThenDashboardOrder(t *testing.T) {
	workspaces := []Workspace{
		{ID: "none", Name: "none", Repos: []RepoStatus{{Name: "cargo-quote"}}},
		{ID: "green", Name: "green", Repos: []RepoStatus{repo("offer", git.CheckPassed)}},
		{ID: "mixed", Name: "mixed", Repos: []RepoStatus{repo("offer", git.CheckPassed), repo("product", git.CheckRunning)}},
		{ID: "unknown", Name: "unknown", Repos: []RepoStatus{repo("offer", git.CheckUnknown)}},
		{ID: "red", Name: "red", Repos: []RepoStatus{repo("offer", git.CheckFailed)}},
		{ID: "green2", Name: "green2", Repos: []RepoStatus{repo("offer", git.CheckPassed)}},
	}

	var got []string
	for _, l := range BuildLines(workspaces) {
		got = append(got, l.WorkspaceID+"/"+l.Repo)
	}

	expectedOutput := "red/offer mixed/offer mixed/product unknown/offer green/offer green2/offer none/cargo-quote"
	if strings.Join(got, " ") != expectedOutput {
		t.Fatalf("order = %q, want %q", strings.Join(got, " "), expectedOutput)
	}
}

// Breaks if a failed glab lookup renders as anything but `?` — in particular
// as green or as "no MR".
func TestShouldRenderFailedLookupAsQuestionMark(t *testing.T) {
	m := New()
	m.SetSize(120, 10)
	m.Show()
	failed := RepoStatus{Name: "offer", MRs: []git.RepoChecks{{Repo: "offer", State: git.CheckUnknown, Err: errors.New("glab mr list: 401 Unauthorized")}}}
	m.SetData([]Workspace{{ID: "ws", Name: "PE-1", Repos: []RepoStatus{failed}}}, time.Unix(0, 0))

	screen := ansi.Strip(m.View(time.Unix(90, 0)))

	if !strings.Contains(screen, "? unknown") || !strings.Contains(screen, "401 Unauthorized") || strings.Contains(screen, "passed") {
		t.Fatalf("screen does not show the failed lookup as `?`:\n%s", screen)
	}
}

// Breaks if a repo's MRs stop getting one line each under one workspace and
// repo heading, lose the order the rules gave them, lose their relation
// labels, or if a workspace stops sorting by its worst MR rather than its
// first.
func TestShouldListEachRelatedMRUnderItsWorkspaceAndRepo(t *testing.T) {
	mr := func(iid int, state git.CheckState, rel git.Relation) git.RepoChecks {
		return git.RepoChecks{Repo: "offer", State: state, Relations: rel, MR: &git.MergeRequest{IID: iid, TargetBranch: "PE-1"}}
	}
	workspaces := []Workspace{
		{ID: "green", Name: "green", Repos: []RepoStatus{repo("offer", git.CheckPassed)}},
		{ID: "stack", Name: "PE-2", Repos: []RepoStatus{
			{Name: "offer", MRs: []git.RepoChecks{mr(2, git.CheckPassed, git.RelBranch), mr(3, git.CheckFailed, git.RelStacked)}},
			{Name: "product"},
		}},
	}
	m := New()
	m.SetSize(120, 12)
	m.Show()
	m.SetData(workspaces, time.Unix(0, 0))

	var got []string
	for _, line := range strings.Split(ansi.Strip(m.View(time.Unix(0, 0))), "\n")[2:6] {
		got = append(got, strings.Join(strings.Fields(line), " "))
	}

	expectedOutput := []string{
		"PE-2 offer !2 ✓ passed branch",
		"!3 ✗ failed stacked on PE-1",
		"product — no MR",
		"green offer !1 ✓ passed",
	}
	if strings.Join(got, "|") != strings.Join(expectedOutput, "|") {
		t.Fatalf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(expectedOutput, "\n"))
	}
}
