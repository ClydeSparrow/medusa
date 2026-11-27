package app

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/config"
	"github.com/Skowt/medusa/internal/logging"
	"github.com/Skowt/medusa/internal/ui/common"
	"github.com/Skowt/medusa/internal/ui/ticketlaunch"
)

const noTicketLaunchMessage = `Ticket launch is not configured. Add "ticket_launch": {"repo_roots": ["~/Projects/services"], "link_template": "https://jira.example/browse/{key}", "prefixes": {"PE": "/plugin:skill"}} to %s`

// handleShowTicketLaunch opens the ticket dialog and scans the repo roots.
func (a *App) handleShowTicketLaunch() tea.Cmd {
	launch := a.config.TicketLaunch
	if launch == nil {
		return a.toast.ShowWarning(fmt.Sprintf(noTicketLaunchMessage, a.config.Paths.ConfigPath))
	}
	a.launch.ticket = ticketlaunch.New(ticketlaunch.Config{
		Skills:     launch.Skills(),
		Profiles:   a.listProfiles(),
		SkillFor:   launch.SkillIndex,
		ProfileFor: a.profileForPrefix,
		Link:       launch.Link,
		Validate: func(key string, paths []string) string {
			return a.validateNewWorkspaceName(key, repoRefs(paths))
		},
	})
	a.launch.ticket.SetSize(a.width, a.height)
	a.launch.ticket.SetShowKeymapHints(a.config.UI.ShowKeymapHints)
	return a.scanReposCmd()
}

// profileForPrefix is the last profile used for a prefix, else the last
// profile used at all.
func (a *App) profileForPrefix(prefix string) string {
	if p := a.config.UI.LastProfileByPrefix[prefix]; p != "" {
		return p
	}
	return a.config.UI.LastProfile
}

// routeTicketDialogInput gives the ticket dialog every key and paste while it
// is up; clicks and wheel are swallowed so they cannot reach the agent.
func (a *App) routeTicketDialogInput(msg tea.Msg) (bool, tea.Cmd) {
	if !a.launch.ticket.Visible() {
		return false, nil
	}
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg:
		action := a.launch.ticket.Update(msg)
		if action.Kind == ticketlaunch.ActionSubmit {
			return true, a.startTicketLaunch(action)
		}
	case tea.MouseClickMsg, tea.MouseWheelMsg:
	default:
		return false, nil
	}
	return true, nil
}

// startTicketLaunch remembers the profile, parks the first prompt under the
// new workspace's name and creates the workspace from the latest remote
// default branch, as the Base Branch dialog's first option does.
func (a *App) startTicketLaunch(action ticketlaunch.Action) tea.Cmd {
	prefix := ticketlaunch.KeyPrefix(action.Key)
	if a.config.UI.LastProfileByPrefix == nil {
		a.config.UI.LastProfileByPrefix = map[string]string{}
	}
	a.config.UI.LastProfileByPrefix[prefix] = action.Profile
	a.config.UI.LastProfile = action.Profile
	if err := a.config.SaveUISettings(); err != nil {
		logging.Warn("Ticket launch: saving UI settings failed: %v", err)
	}
	if a.launch.prompts == nil {
		a.launch.prompts = map[string]string{}
	}
	a.launch.prompts[action.Key] = ticketPrompt(a.config.TicketLaunch, action)

	repos := repoRefs(action.Paths)
	a.creationOverlay = common.NewProgressOverlay("Creating Workspace", []string{"Fetching latest changes", "Creating worktree", "Copying gitignored files"})
	a.creationOverlay.SetStepDetail(repos[0].Name)
	a.creationOverlay.SetSize(a.width, a.height)
	return a.fetchRemoteBase(repos, action.Key, action.Profile, "", true)
}

func ticketPrompt(launch *config.TicketLaunch, action ticketlaunch.Action) string {
	return action.Skill + " " + launch.Link(action.Key)
}

// hasPendingFirstPrompt reports whether a ticket launch waits on this
// workspace, which then gets an agent even with auto-start off.
func (a *App) hasPendingFirstPrompt(name string) bool {
	_, ok := a.launch.prompts[name]
	return ok
}

// takeFirstPrompt returns and forgets the workspace's first prompt. Taking it
// is what makes it run once: nothing else holds a copy.
func (a *App) takeFirstPrompt(name string) string {
	prompt := a.launch.prompts[name]
	delete(a.launch.prompts, name)
	return prompt
}
