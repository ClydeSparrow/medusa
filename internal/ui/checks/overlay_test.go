package checks

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/git"
)

// Breaks if `s` on a passing job refuses to send when there is exactly one
// failed job to mean, or sends a passing job's log.
func TestShouldSendTheOnlyFailedJobWhenCursorIsOnAPassingJob(t *testing.T) {
	o := New()
	o.Open("ws", "ws")
	o.SetRepos([]git.RepoChecks{{
		MR: &git.MergeRequest{IID: 1834},
		Pipeline: &git.Pipeline{Jobs: []git.Job{
			{ID: 1, Name: "lint", Status: "success"},
			{ID: 2, Name: "test:unit", Status: "failed"},
		}},
	}})
	o.Update(tea.KeyPressMsg{Code: 'j', Text: "j"}) // failed jobs list first, so this lands on lint

	action := o.Update(tea.KeyPressMsg{Code: 's', Text: "s"})

	if action.Kind != ActionSendJob || action.Job.Job.Name != "test:unit" {
		t.Fatalf("action = %+v, want ActionSendJob for test:unit", action)
	}
}
