package dashboard

import (
	"slices"
	"testing"
	"time"

	"github.com/Skowt/medusa/internal/data"
)

func workspaceNames(list []*data.Workspace) []string {
	names := make([]string, 0, len(list))
	for _, ws := range list {
		names = append(names, ws.Name)
	}
	return names
}

// Breaks if LiveWorkspaces (the MR & CI monitor's list) drifts from the order
// the sidebar renders: dragged positions, the manual group order and
// Ungrouped-last must all match the pane.
func TestShouldListLiveWorkspacesInSidebarOrder(t *testing.T) {
	m := New()
	m.SetWorkspaces([]*data.Workspace{
		mkWS("loose", "", []string{"medusa"}, time.Unix(1, 0)),
		mkWS("b-old", "beta", []string{"medusa"}, time.Unix(2, 0)),
		withSortKey(mkWS("b-placed", "beta", []string{"medusa"}, time.Unix(3, 0)), 10),
		mkWS("a-only", "alpha", []string{"medusa"}, time.Unix(4, 0)),
	})
	m.SetGroupOrder([]string{"beta"})

	got := workspaceNames(m.LiveWorkspaces())
	want := workspaceRowNames(m)
	if !slices.Equal(got, want) {
		t.Fatalf("LiveWorkspaces = %v, sidebar rows = %v", got, want)
	}
	if expected := []string{"b-placed", "b-old", "a-only", "loose"}; !slices.Equal(got, expected) {
		t.Fatalf("LiveWorkspaces = %v, want %v", got, expected)
	}
}

// Breaks if a collapsed group's members drop out of the monitor: they render
// no rows, but their MRs still matter.
func TestShouldKeepCollapsedGroupMembersInLiveWorkspaces(t *testing.T) {
	m := New()
	m.SetWorkspaces([]*data.Workspace{
		mkWS("hidden", "alpha", []string{"medusa"}, time.Unix(1, 0)),
		mkWS("shown", "", []string{"medusa"}, time.Unix(2, 0)),
	})
	m.SetCollapsedGroups(map[string]bool{"alpha": true})
	m.rebuildRows()

	if got := workspaceNames(m.LiveWorkspaces()); !slices.Equal(got, []string{"hidden", "shown"}) {
		t.Fatalf("LiveWorkspaces = %v, want collapsed members included", got)
	}
}
