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
	return RepoStatus{Name: name, Checks: &git.RepoChecks{Repo: name, State: state, MR: &git.MergeRequest{IID: 1}}}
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
		got = append(got, l.WorkspaceID+"/"+l.Repo.Name)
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
	failed := RepoStatus{Name: "offer", Checks: &git.RepoChecks{Repo: "offer", State: git.CheckUnknown, Err: errors.New("glab mr list: 401 Unauthorized")}}
	m.SetData([]Workspace{{ID: "ws", Name: "PE-1", Repos: []RepoStatus{failed}}}, time.Unix(0, 0))

	screen := ansi.Strip(m.View(time.Unix(90, 0)))

	if !strings.Contains(screen, "? unknown") || !strings.Contains(screen, "401 Unauthorized") || strings.Contains(screen, "passed") {
		t.Fatalf("screen does not show the failed lookup as `?`:\n%s", screen)
	}
}
