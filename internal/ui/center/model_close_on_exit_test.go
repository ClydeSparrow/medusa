package center

import (
	"testing"

	"github.com/Skowt/medusa/internal/data"
)

func commandTab(id string, ws *data.Workspace, closeOnExit bool) *Tab {
	return &Tab{ID: TabID(id), Assistant: "script", Workspace: ws, UserCommand: true, CloseOnExit: closeOnExit}
}

func tabIDs(tabs []*Tab) []TabID {
	ids := make([]TabID, len(tabs))
	for i, tab := range tabs {
		ids[i] = tab.ID
	}
	return ids
}

// Breaks if an exited command's tab survives, or if the close targets the
// workspace on screen instead of the one the command ran in.
func TestShouldCloseExitedCommandTabInItsOwnWorkspace(t *testing.T) {
	m := newTestModel()
	shown := newTestWorkspace("shown", "/repo/shown")
	other := newTestWorkspace("other", "/repo/other")
	m.SetWorkspace(shown)
	shownTab := &Tab{ID: "shown-1", Assistant: "claude", Workspace: shown}
	m.tabsByWorkspace[string(shown.ID())] = []*Tab{shownTab}
	m.tabsByWorkspace[string(other.ID())] = []*Tab{
		{ID: "agent", Assistant: "claude", Workspace: other},
		commandTab("lazygit", other, true),
	}

	m.updateCommandExitProbe(commandExitProbe{
		Stopped: PTYStopped{WorkspaceID: string(other.ID()), TabID: "lazygit"},
		Ended:   true,
	})

	if got := tabIDs(m.tabsByWorkspace[string(other.ID())]); len(got) != 1 || got[0] != "agent" {
		t.Fatalf("other workspace tabs = %v, want [agent]", got)
	}
	if got := tabIDs(m.tabsByWorkspace[string(shown.ID())]); len(got) != 1 {
		t.Fatalf("shown workspace lost a tab: %v", got)
	}
}

// Breaks if keep_open stops meaning "behave like a run-script tab": the tab
// must stay, detached for reattach, rather than being probed and closed.
func TestShouldKeepKeepOpenCommandTabAfterExit(t *testing.T) {
	m := newTestModel()
	ws := newTestWorkspace("ws", "/repo/ws")
	m.SetWorkspace(ws)
	tab := commandTab("tests", ws, false)
	m.tabsByWorkspace[string(ws.ID())] = []*Tab{tab}

	m.updatePTYStopped(PTYStopped{WorkspaceID: string(ws.ID()), TabID: "tests"})

	if got := m.tabsByWorkspace[string(ws.ID())]; len(got) != 1 {
		t.Fatalf("keep_open tab was removed")
	}
	tab.mu.Lock()
	detached := tab.Detached
	tab.mu.Unlock()
	if !detached {
		t.Fatalf("keep_open tab should take the run-script path (detached), it did not")
	}
}

// Breaks if restarting the run scripts (prefix r) kills a user command the
// user started in the same workspace.
func TestShouldKeepUserCommandTabsWhenRunScriptsRestart(t *testing.T) {
	m := newTestModel()
	ws := newTestWorkspace("ws", "/repo/ws")
	m.SetWorkspace(ws)
	m.tabsByWorkspace[string(ws.ID())] = []*Tab{
		{ID: "dev", Assistant: "script", Workspace: ws},
		commandTab("lazygit", ws, true),
	}

	m.CloseScriptTabs(string(ws.ID()))

	if got := tabIDs(m.tabsByWorkspace[string(ws.ID())]); len(got) != 1 || got[0] != "lazygit" {
		t.Fatalf("tabs after run-script restart = %v, want [lazygit]", got)
	}
}
