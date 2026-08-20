package dashboard

import (
	"testing"
	"time"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/messages"
)

func sectionLabels(m *Model) []string {
	var labels []string
	for _, r := range m.rows {
		if r.Type == RowSectionHeader && r.IsUserGroup {
			labels = append(labels, r.Label)
		}
	}
	return labels
}

func memberNames(m *Model, label string) []string {
	var names []string
	inSection := false
	for _, r := range m.rows {
		switch {
		case r.Type == RowSectionHeader && r.IsUserGroup:
			inSection = r.Label == label
		case r.Type == RowWorkspace && inSection && r.Workspace != nil:
			names = append(names, r.Workspace.Name)
		}
	}
	return names
}

func TestRebuildRows_OrderOverridesCreated(t *testing.T) {
	m := New()
	oldest := mkWS("oldest", "ship", []string{"medusa"}, time.Unix(1, 0))
	newest := mkWS("newest", "ship", []string{"medusa"}, time.Unix(2, 0))
	oldest.Order = 2
	newest.Order = 1
	m.workspaces = []*data.Workspace{oldest, newest}
	m.rebuildRows()

	got := memberNames(m, "ship")
	if len(got) != 2 || got[0] != "newest" || got[1] != "oldest" {
		t.Fatalf("got %v, want [newest oldest]", got)
	}
}

// A workspace created into an already-ordered group has Order 0 and must land
// at the bottom, matching the newest-at-bottom default.
func TestRebuildRows_UnorderedWorkspaceSortsLast(t *testing.T) {
	m := New()
	moved := mkWS("moved", "ship", []string{"medusa"}, time.Unix(9, 0))
	moved.Order = 1
	fresh := mkWS("fresh", "ship", []string{"medusa"}, time.Unix(1, 0))
	m.workspaces = []*data.Workspace{fresh, moved}
	m.rebuildRows()

	got := memberNames(m, "ship")
	if len(got) != 2 || got[0] != "moved" || got[1] != "fresh" {
		t.Fatalf("got %v, want [moved fresh]", got)
	}
}

func TestRebuildRows_GroupOrderPlacesUngroupedFirst(t *testing.T) {
	m := New()
	m.SetGroupOrder([]string{"", "ship"})
	m.workspaces = []*data.Workspace{
		mkWS("tagged", "ship", []string{"medusa"}, time.Unix(1, 0)),
		mkWS("loose", "", []string{"medusa"}, time.Unix(2, 0)),
	}
	m.rebuildRows()

	got := sectionLabels(m)
	if len(got) != 2 || got[0] != "Ungrouped" || got[1] != "ship" {
		t.Fatalf("got %v, want [Ungrouped ship]", got)
	}
}

// Groups the user never moved keep alphabetical order, after the ones they did,
// and a stale entry for a group that no longer exists is ignored.
func TestRebuildRows_UnorderedGroupsFollowAlphabetically(t *testing.T) {
	m := New()
	m.SetGroupOrder([]string{"gone", "zulu"})
	m.workspaces = []*data.Workspace{
		mkWS("a", "alpha", []string{"medusa"}, time.Unix(1, 0)),
		mkWS("z", "zulu", []string{"medusa"}, time.Unix(2, 0)),
		mkWS("b", "bravo", []string{"medusa"}, time.Unix(3, 0)),
	}
	m.rebuildRows()

	got := sectionLabels(m)
	want := []string{"zulu", "alpha", "bravo"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestHandleMove_ClampsAtSectionEdges(t *testing.T) {
	m := New()
	m.workspaces = []*data.Workspace{
		mkWS("first", "ship", []string{"medusa"}, time.Unix(1, 0)),
		mkWS("second", "ship", []string{"medusa"}, time.Unix(2, 0)),
	}
	m.rebuildRows()

	// Cursor on the section's first workspace: the row after its header.
	m.cursor = 0
	for i, r := range m.rows {
		if r.Type == RowWorkspace {
			m.cursor = i
			break
		}
	}

	if cmd := m.handleMove(1); cmd == nil {
		t.Fatal("moving the first workspace down returned no command")
	} else if msg, ok := cmd().(messages.MoveWorkspace); !ok || msg.Delta != 1 {
		t.Fatalf("got %#v, want MoveWorkspace{Delta: 1}", cmd())
	}

	// Clamping itself lives in the app handler, but the dashboard must not emit
	// a move for rows that have no manual order at all.
	m.cursor = 0 // RowHome
	if cmd := m.handleMove(1); cmd != nil {
		t.Fatal("home row emitted a move")
	}
}

func TestHandleMove_GroupHeaderCarriesDisplayOrder(t *testing.T) {
	m := New()
	m.workspaces = []*data.Workspace{
		mkWS("a", "alpha", []string{"medusa"}, time.Unix(1, 0)),
		mkWS("b", "bravo", []string{"medusa"}, time.Unix(2, 0)),
		mkWS("c", "", []string{"medusa"}, time.Unix(3, 0)),
	}
	m.rebuildRows()
	for i, r := range m.rows {
		if r.Type == RowSectionHeader && r.Label == "bravo" {
			m.cursor = i
			break
		}
	}

	cmd := m.handleMove(-1)
	if cmd == nil {
		t.Fatal("group header emitted no move")
	}
	msg, ok := cmd().(messages.MoveGroup)
	if !ok {
		t.Fatalf("got %#v, want MoveGroup", cmd())
	}
	if msg.Label != "bravo" || msg.Delta != -1 {
		t.Fatalf("got %+v, want bravo/-1", msg)
	}
	want := []string{"alpha", "bravo", ""}
	if len(msg.Order) != len(want) {
		t.Fatalf("order = %v, want %v", msg.Order, want)
	}
	for i := range want {
		if msg.Order[i] != want[i] {
			t.Fatalf("order = %v, want %v", msg.Order, want)
		}
	}
}

// Moving a group must leave the cursor on that group's header, not on whatever
// row inherits the old index.
func TestRebuildRows_CursorFollowsMovedGroupHeader(t *testing.T) {
	m := New()
	m.workspaces = []*data.Workspace{
		mkWS("a", "alpha", []string{"medusa"}, time.Unix(1, 0)),
		mkWS("b", "bravo", []string{"medusa"}, time.Unix(2, 0)),
	}
	m.rebuildRows()
	for i, r := range m.rows {
		if r.Type == RowSectionHeader && r.Label == "bravo" {
			m.cursor = i
			break
		}
	}

	m.SetGroupOrder([]string{"bravo", "alpha"})
	m.rebuildRows()

	row := m.rows[m.cursor]
	if row.Type != RowSectionHeader || row.Label != "bravo" {
		t.Fatalf("cursor landed on %+v, want the bravo header", row)
	}
}
