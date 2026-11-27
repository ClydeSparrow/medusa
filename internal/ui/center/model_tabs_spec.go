package center

import (
	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/messages"
	appPty "github.com/Skowt/medusa/internal/pty"
)

// agentTabSpec is everything one agent tab launch needs.
type agentTabSpec struct {
	assistant        string
	sessionName      string // "" picks the next free tmux session name
	displayName      string
	claudeSessionID  string // "" starts a fresh conversation
	activate         bool
	isolated         bool
	allowUnsandboxed bool
	permissionMode   string
	fullscreen       bool
	chrome           bool
	// firstPrompt is set only by a LaunchAgent that asked for one. It is not
	// part of data.TabInfo, so no restore, reattach or restart can carry it.
	firstPrompt string
}

// launchSpec builds a new tab's spec. Fullscreen and Chrome are Claude-only
// launch options, so they are ignored for other assistants.
func launchSpec(msg messages.LaunchAgent) agentTabSpec {
	isClaude := appPty.AgentType(msg.Assistant) == appPty.AgentClaude
	return agentTabSpec{
		assistant:        msg.Assistant,
		activate:         true,
		isolated:         msg.Isolated,
		allowUnsandboxed: msg.AllowUnsandboxedCommands,
		permissionMode:   msg.PermissionMode,
		fullscreen:       msg.Fullscreen && isClaude,
		chrome:           msg.Chrome && isClaude,
		firstPrompt:      msg.FirstPrompt,
	}
}

// restoredSpec rebuilds a persisted tab's spec. It never has a first prompt:
// that prompt ran at the tab's first launch.
func restoredSpec(tab data.TabInfo, sessionName string, activate bool) agentTabSpec {
	return agentTabSpec{
		assistant:        tab.Assistant,
		sessionName:      sessionName,
		displayName:      tab.Name,
		claudeSessionID:  tab.ClaudeSessionID,
		activate:         activate,
		isolated:         tab.Isolated,
		allowUnsandboxed: tab.AllowUnsandboxedCommands,
		permissionMode:   tab.PermissionMode,
		fullscreen:       tab.Fullscreen,
		chrome:           tab.Chrome,
	}
}

// agentOptions returns the launch options and the Claude session ID the tab
// will carry: the persisted one resumed, or a fresh one.
func (s agentTabSpec) agentOptions() (appPty.AgentOptions, string) {
	opts := appPty.AgentOptions{
		Isolated:                 s.isolated,
		AllowUnsandboxedCommands: s.allowUnsandboxed,
		PermissionMode:           s.permissionMode,
		Fullscreen:               s.fullscreen,
		Chrome:                   s.chrome,
		FirstPrompt:              s.firstPrompt,
	}
	if appPty.AgentType(s.assistant) != appPty.AgentClaude {
		return opts, s.claudeSessionID
	}
	if s.claudeSessionID != "" {
		opts.ClaudeSessionID = s.claudeSessionID
		opts.Resume = true
		return opts, s.claudeSessionID
	}
	opts.ClaudeSessionID = appPty.GenerateSessionID()
	return opts, opts.ClaudeSessionID
}
