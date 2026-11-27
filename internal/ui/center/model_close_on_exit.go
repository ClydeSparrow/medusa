package center

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/tmux"
	"github.com/Skowt/medusa/internal/ui/common"
)

// commandExitProbe reports, for a close-on-exit tab whose PTY stopped, whether
// its tmux session is gone — that is, whether the command itself exited.
type commandExitProbe struct {
	Stopped PTYStopped
	Ended   bool
}

// probeCommandExit replaces the restart/reattach path for close-on-exit tabs.
// When the command exits, tmux destroys its session and the attach client
// ends, which is what stops the PTY; reattaching would only fail. The probe
// tells that apart from a PTY that died while the session lives on.
func (m *Model) probeCommandExit(tab *Tab, stopped PTYStopped) tea.Cmd {
	m.stopPTYReader(tab)
	tab.mu.Lock()
	sessionName := tab.SessionName
	tab.mu.Unlock()
	opts := m.getTmuxOptions()
	return func() tea.Msg {
		state, err := tmux.SessionStateFor(sessionName, opts)
		ended := err == nil && (!state.Exists || !state.HasLivePane)
		return commandExitProbe{Stopped: stopped, Ended: ended}
	}
}

// updateCommandExitProbe closes the tab when the command exited, and falls back
// to the run-script behaviour when only the PTY died.
func (m *Model) updateCommandExitProbe(msg commandExitProbe) tea.Cmd {
	if msg.Ended {
		return m.closeExitedCommandTab(msg.Stopped.WorkspaceID, msg.Stopped.TabID)
	}
	return m.restartOrReattachStoppedPTY(msg.Stopped)
}

// closeExitedCommandTab closes a close-on-exit tab in whichever workspace holds
// it. TabStateChanged persists that workspace; TabClosed alone persists only
// the one on screen.
func (m *Model) closeExitedCommandTab(wsID string, tabID TabID) tea.Cmd {
	wsID = m.resolveWSID(wsID)
	for i, tab := range m.tabsByWorkspace[wsID] {
		if tab == nil || tab.ID != tabID || tab.isClosed() {
			continue
		}
		closeCmd := m.closeTabIn(wsID, i)
		return common.SafeBatch(closeCmd, func() tea.Msg {
			return messages.TabStateChanged{WorkspaceID: wsID, TabID: string(tabID)}
		})
	}
	return nil
}
