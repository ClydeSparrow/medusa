package center

import (
	"os"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/logging"
	"github.com/Skowt/medusa/internal/messages"
	appPty "github.com/Skowt/medusa/internal/pty"
)

// agentTabOptions carries the per-tab launch settings from the New Tab dialog
// (or a restore) down to the agent. Claude reads the sandbox/permission/Chrome
// fields, Codex the codex ones and Gemini its mode; each ignores the others'.
type agentTabOptions struct {
	Isolated                 bool
	AllowUnsandboxedCommands bool
	PermissionMode           string
	Chrome                   bool
	CodexSandbox             string
	CodexAuto                bool
	GeminiMode               string
	// LaunchSessionName is not a launch flag. It rides along so a tab restored
	// by reattaching to a renamed session still knows the name its running
	// agent sends on its hooks (see data.TabInfo).
	LaunchSessionName string
	// FirstPrompt is set only by a LaunchAgent that asked for one. It is not
	// part of data.TabInfo, so no restore, reattach or restart can carry it.
	FirstPrompt string
}

// launchTabOptions builds a new tab's settings from the launch request.
func launchTabOptions(msg messages.LaunchAgent) agentTabOptions {
	return agentTabOptions{
		Isolated:                 msg.Isolated,
		AllowUnsandboxedCommands: msg.AllowUnsandboxedCommands,
		PermissionMode:           msg.PermissionMode,
		Chrome:                   msg.Chrome,
		CodexSandbox:             msg.CodexSandbox,
		CodexAuto:                msg.CodexAuto,
		GeminiMode:               msg.GeminiMode,
		FirstPrompt:              msg.FirstPrompt,
	}
}

// agentTabOptionsFromTab rebuilds the launch settings of an existing tab, for
// the restore and restart paths. It never has a first prompt: that prompt ran
// at the tab's first launch.
func agentTabOptionsFromTab(tab *Tab) agentTabOptions {
	return agentTabOptions{
		Isolated:                 tab.Isolated,
		AllowUnsandboxedCommands: tab.AllowUnsandboxedCommands,
		PermissionMode:           tab.PermissionMode,
		Chrome:                   tab.Chrome,
		CodexSandbox:             tab.CodexSandbox,
		CodexAuto:                tab.CodexAuto,
		GeminiMode:               tab.GeminiMode,
		LaunchSessionName:        tab.LaunchSessionName,
	}
}

// agentTabOptionsFromTabInfo rebuilds the launch settings of a persisted tab.
// Like agentTabOptionsFromTab, it never carries a first prompt.
func agentTabOptionsFromTabInfo(info data.TabInfo) agentTabOptions {
	return agentTabOptions{
		Isolated:                 info.Isolated,
		AllowUnsandboxedCommands: info.AllowUnsandboxedCommands,
		PermissionMode:           info.PermissionMode,
		Chrome:                   info.Chrome,
		CodexSandbox:             info.CodexSandbox,
		CodexAuto:                info.CodexAuto,
		GeminiMode:               info.GeminiMode,
		LaunchSessionName:        info.LaunchSessionName,
	}
}

// forAssistant drops the settings that belong to another assistant, so a tab
// can never be launched with flags its agent does not take.
func (o agentTabOptions) forAssistant(assistant string) agentTabOptions {
	switch appPty.AgentType(assistant) {
	case appPty.AgentCodex:
		return agentTabOptions{
			CodexSandbox:      o.CodexSandbox,
			CodexAuto:         o.CodexAuto,
			LaunchSessionName: o.LaunchSessionName,
			FirstPrompt:       o.FirstPrompt,
		}
	case appPty.AgentGemini:
		return agentTabOptions{
			GeminiMode:        o.GeminiMode,
			LaunchSessionName: o.LaunchSessionName,
			FirstPrompt:       o.FirstPrompt,
		}
	}
	return agentTabOptions{
		Isolated:                 o.Isolated,
		AllowUnsandboxedCommands: o.AllowUnsandboxedCommands,
		PermissionMode:           o.PermissionMode,
		Chrome:                   o.Chrome,
		LaunchSessionName:        o.LaunchSessionName,
		FirstPrompt:              o.FirstPrompt,
	}
}

// agentOptions converts the tab settings into the launch options the pty layer
// takes. The first prompt is not among them: see withSession.
func (o agentTabOptions) agentOptions() appPty.AgentOptions {
	return appPty.AgentOptions{
		Isolated:                 o.Isolated,
		AllowUnsandboxedCommands: o.AllowUnsandboxedCommands,
		PermissionMode:           o.PermissionMode,
		Chrome:                   o.Chrome,
		CodexSandbox:             o.CodexSandbox,
		CodexAuto:                o.CodexAuto,
		GeminiMode:               o.GeminiMode,
	}
}

// withSession returns the launch options and the session ID the tab will
// carry. Claude resumes a persisted ID or gets a fresh one; Codex and agy mint
// their own, so only a restore (which resumes the ID the SessionStart hook
// reported) sets one.
func (o agentTabOptions) withSession(assistant, claudeSessionID string) (appPty.AgentOptions, string) {
	opts := o.agentOptions()
	switch appPty.AgentType(assistant) {
	case appPty.AgentClaude, appPty.AgentCodex, appPty.AgentGemini:
	default:
		return opts, claudeSessionID
	}
	if claudeSessionID != "" {
		opts.ClaudeSessionID = claudeSessionID
		opts.Resume = true
		return opts, claudeSessionID
	}
	if appPty.AgentType(assistant) == appPty.AgentClaude {
		claudeSessionID = appPty.GenerateSessionID()
		opts.ClaudeSessionID = claudeSessionID
	}
	return opts, claudeSessionID
}

// attachFirstPrompt writes the first prompt to a file the agent command reads
// and deletes. A resumed launch never gets one. The returned cleanup removes
// the file and must run when the launch fails before the agent read it.
func attachFirstPrompt(opts *appPty.AgentOptions, prompt string) (cleanup func(), err error) {
	noop := func() {}
	if prompt == "" || opts.Resume {
		return noop, nil
	}
	path, err := appPty.WritePromptFile(prompt)
	if err != nil {
		return noop, err
	}
	opts.InitialPromptFile = path
	return func() {
		if rmErr := os.Remove(path); rmErr != nil && !os.IsNotExist(rmErr) {
			logging.Warn("Failed to remove first-prompt file %s: %v", path, rmErr)
		}
	}, nil
}
