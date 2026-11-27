package center

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// claudeAssistant is the Assistant value of a Claude agent tab.
const claudeAssistant = "claude"

const (
	bracketedPasteStart = "\x1b[200~"
	bracketedPasteEnd   = "\x1b[201~"
)

// PasteTarget names one agent tab text can be pasted into.
type PasteTarget struct {
	WorkspaceID string
	TabID       TabID
	Name        string
}

// AgentPasteTarget returns the workspace's most recently active Claude tab:
// its active tab when that is a Claude tab, otherwise the Claude tab that
// printed most recently. ok is false when the workspace has none.
func (m *Model) AgentPasteTarget(wsID string) (PasteTarget, bool) {
	tabs := m.tabsByWorkspace[wsID]
	var best *Tab
	for i, tab := range tabs {
		if !isLiveClaudeTab(tab) {
			continue
		}
		if i == m.activeTabByWorkspace[wsID] {
			best = tab
			break
		}
		if best == nil || !tab.lastOutputAt.Before(best.lastOutputAt) {
			best = tab
		}
	}
	if best == nil {
		return PasteTarget{}, false
	}
	return PasteTarget{WorkspaceID: wsID, TabID: best.ID, Name: tabDisplayName(best)}, true
}

func isLiveClaudeTab(tab *Tab) bool {
	if tab == nil || tab.isClosed() || tab.Assistant != claudeAssistant {
		return false
	}
	tab.mu.Lock()
	defer tab.mu.Unlock()
	return tab.Agent != nil && tab.Agent.Terminal != nil
}

func tabDisplayName(tab *Tab) string {
	if tab.Name != "" {
		return tab.Name
	}
	return tab.Assistant
}

// PasteToAgent pastes text into the target tab as one bracketed paste. It
// never sends Enter: the user reads the pasted text and submits it.
func (m *Model) PasteToAgent(target PasteTarget, text string) error {
	for _, tab := range m.tabsByWorkspace[target.WorkspaceID] {
		if tab.ID != target.TabID || !isLiveClaudeTab(tab) {
			continue
		}
		tab.mu.Lock()
		terminal := tab.Agent.Terminal
		tab.mu.Unlock()
		return terminal.SendString(agentPastePayload(text))
	}
	return errors.New("the agent tab was closed")
}

// agentPastePayload wraps text in bracketed-paste markers after stripping
// every control byte but newline and tab, and every invalid UTF-8 byte (a raw
// 0x9b is a one-byte CSI). The text comes from GitLab, so an
// embedded ESC[201~ would end the paste early and a CR after it would submit
// whatever followed; with no ESC or CR left, neither can happen.
func agentPastePayload(text string) string {
	return bracketedPasteStart + sanitizePasteText(text) + bracketedPasteEnd
}

func sanitizePasteText(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r == '\r':
			return '\n'
		case r < 0x20 || (r >= 0x7f && r <= 0x9f) || r == utf8.RuneError:
			return -1
		}
		return r
	}, text)
}
