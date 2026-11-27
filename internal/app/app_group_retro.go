package app

import (
	"os"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/logging"
	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/retro"
	"github.com/Skowt/medusa/internal/skillstats"
)

// setGroupRetroEnabled applies the opt-in group retro setting to the two
// places that expose its key: the dashboard and the help overlay.
func (a *App) setGroupRetroEnabled(enabled bool) {
	if a.config != nil {
		a.config.UI.GroupRetro = enabled
	}
	a.dashboard.SetGroupRetroEnabled(enabled)
	a.helpOverlay.SetGroupRetroEnabled(enabled)
}

// handleBuildGroupRetro writes a group's retro bundle. The workspace snapshot
// is taken here on the UI thread; reading the journal and every transcript
// happens in the returned command.
func (a *App) handleBuildGroupRetro(msg messages.BuildGroupRetro) tea.Cmd {
	if msg.Label == "" || a.config == nil || a.journal == nil {
		return nil
	}

	input := retro.Input{
		Label:          msg.Label,
		Workspaces:     a.groupRetroWorkspaces(msg.Label),
		WorkspacesRoot: a.config.Paths.WorkspacesRoot,
		OutRoot:        a.config.Paths.RetrosRoot,
		Now:            time.Now(),
	}
	store := a.journal
	profilesRoot := a.config.Paths.ProfilesRoot

	return func() tea.Msg {
		entries, err := store.Read(input.Label)
		if err != nil {
			logging.Error("Failed to read journal for retro of group %s: %v", input.Label, err)
			return messages.Toast{Message: "Retro failed: " + err.Error(), Level: messages.ToastError}
		}
		input.Journal = entries
		input.Transcripts = skillstats.DiscoverTranscripts(profilesRoot, claudeProjectsDir())

		bundle, err := retro.Build(input)
		if err != nil {
			logging.Error("Failed to build retro for group %s: %v", input.Label, err)
			return messages.Toast{Message: "Retro failed: " + err.Error(), Level: messages.ToastError}
		}
		return messages.Toast{Message: "Retro bundle written to " + bundle.Dir, Level: messages.ToastSuccess}
	}
}

// groupRetroWorkspaces snapshots every registry workspace in the group,
// archived ones included, into values the command can read off the UI thread.
func (a *App) groupRetroWorkspaces(label string) []retro.Workspace {
	var snapshots []retro.Workspace
	for _, ws := range a.allWorkspaces {
		if ws.Group != label {
			continue
		}
		snapshots = append(snapshots, retroWorkspaceSnapshot(ws))
	}
	return snapshots
}

func retroWorkspaceSnapshot(ws *data.Workspace) retro.Workspace {
	repos := make([]string, 0, len(ws.Repos))
	for _, repo := range ws.Repos {
		repos = append(repos, repo.Name)
	}
	return retro.Workspace{
		Name:          ws.Name,
		Branch:        ws.Branch(),
		Status:        string(ws.Status),
		Repos:         repos,
		Roots:         append([]string{ws.Root()}, ws.AllRoots()...),
		Created:       ws.Created,
		StatusChanged: ws.StatusChanged,
		ArchivedAt:    ws.ArchivedAt,
	}
}

// claudeProjectsDir is Claude Code's own transcript directory, used by
// sessions run outside Medusa. Empty when the home directory is unknown.
func claudeProjectsDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "projects")
}
