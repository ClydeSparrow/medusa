package app

import (
	"path/filepath"
	"testing"

	"github.com/Skowt/medusa/internal/config"
	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/ui/common"
)

func newLaunchTestApp(t *testing.T, launch *config.TicketLaunch) *App {
	t.Helper()
	tmp := t.TempDir()
	return &App{
		config: &config.Config{
			Paths:        &config.Paths{ConfigPath: filepath.Join(tmp, "config.json"), ProfilesRoot: filepath.Join(tmp, "profiles")},
			TicketLaunch: launch,
		},
		keymap:      DefaultKeyMap(),
		toast:       common.NewToastModel(),
		helpOverlay: common.NewHelpOverlay(),
		recents:     data.NewRecentsStore(filepath.Join(tmp, "recents.json")),
	}
}

// Breaks if "Select repos…" stops opening the checklist when repo roots are
// configured, or stops falling back to the file browser when they are not.
func TestShouldOpenChecklistForSelectReposOnlyWithRepoRoots(t *testing.T) {
	tests := []struct {
		name           string
		launch         *config.TicketLaunch
		expectedOutput string
	}{
		{name: "roots configured", launch: &config.TicketLaunch{RepoRoots: []string{t.TempDir()}}, expectedOutput: "checklist"},
		{name: "no ticket_launch", launch: nil, expectedOutput: "file picker"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a := newLaunchTestApp(t, tc.launch)

			_, cmd := a.Update(common.DialogResult{ID: DialogSelectRecentRepos, Confirmed: true, Index: 0})

			got := "nothing"
			switch {
			case a.launch.repoOverlay.Visible() && cmd != nil:
				got = "checklist"
			case a.filePicker != nil && a.filePicker.Visible():
				got = "file picker"
			}
			if got != tc.expectedOutput {
				t.Fatalf("Select repos… opened %s, want %s", got, tc.expectedOutput)
			}
		})
	}
}
