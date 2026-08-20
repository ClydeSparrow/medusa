package data

import "sort"

// SortByOrder puts one sidebar section's workspaces in display order: the
// manual position the user gave them first, then the Created ordering for
// anything never moved. Order is 1-based, so 0 sorts last — a workspace created
// into an already-ordered group lands at the bottom, matching the
// newest-at-bottom default. Ties break by name so output stays deterministic.
//
// The dashboard renders with this and the move handlers reindex with it, so
// both see the same sequence; a second comparator would let a move land next to
// the wrong neighbor.
func SortByOrder(workspaces []*Workspace) {
	sort.SliceStable(workspaces, func(i, j int) bool {
		oi, oj := workspaces[i].Order, workspaces[j].Order
		if oi != oj {
			if oi == 0 || oj == 0 {
				return oj == 0
			}
			return oi < oj
		}
		if workspaces[i].Created.Equal(workspaces[j].Created) {
			return workspaces[i].Name < workspaces[j].Name
		}
		return workspaces[i].Created.Before(workspaces[j].Created)
	})
}
