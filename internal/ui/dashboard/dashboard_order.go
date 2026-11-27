package dashboard

import (
	"sort"
	"strings"

	"github.com/Skowt/medusa/internal/data"
)

// groupSections partitions live workspaces by group ("" = Ungrouped) and
// returns the section keys in display order with each section's members
// sorted as the sidebar shows them: Created ascending, then manual Order.
func groupSections(all []*data.Workspace, groupOrder []string) ([]string, map[string][]*data.Workspace) {
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Created.Equal(all[j].Created) {
			return all[i].Name < all[j].Name
		}
		return all[i].Created.Before(all[j].Created)
	})
	members := make(map[string][]*data.Workspace)
	for _, ws := range all {
		members[ws.Group] = append(members[ws.Group], ws)
	}
	labels := make([]string, 0, len(members))
	for g, ws := range members {
		labels = append(labels, g)
		data.SortByOrder(ws)
	}
	return orderedGroupLabels(labels, groupOrder), members
}

// LiveWorkspaces returns every workspace that is neither archived nor
// orphaned, in sidebar order, members of collapsed groups included.
func (m *Model) LiveWorkspaces() []*data.Workspace {
	live := make([]*data.Workspace, 0, len(m.workspaces))
	for _, ws := range m.workspaces {
		if !ws.Archived() && !ws.IsOrphaned() {
			live = append(live, ws)
		}
	}
	keys, members := groupSections(live, m.groupOrder)
	ordered := make([]*data.Workspace, 0, len(live))
	for _, key := range keys {
		ordered = append(ordered, members[key]...)
	}
	return ordered
}

// orderedGroupLabels arranges the section keys ("" = Ungrouped) present in
// labels: those the user has moved keep their recorded position, and the rest
// follow alphabetically, case-insensitive with a case-sensitive tiebreak, with
// Ungrouped last. Alphabetical order is deliberately a function of the label
// alone — ordering by member timestamps made a group's position depend on which
// of its members were live, so archiving a group's oldest workspace reshuffled
// the sidebar. Stale entries in order (a deleted group) are skipped.
func orderedGroupLabels(labels, order []string) []string {
	present := make(map[string]bool, len(labels))
	for _, l := range labels {
		present[l] = true
	}

	result := make([]string, 0, len(labels))
	placed := make(map[string]bool, len(labels))
	for _, l := range order {
		if present[l] && !placed[l] {
			placed[l] = true
			result = append(result, l)
		}
	}

	rest := make([]string, 0, len(labels))
	for _, l := range labels {
		if !placed[l] {
			rest = append(rest, l)
		}
	}
	sort.SliceStable(rest, func(i, j int) bool {
		if (rest[i] == "") != (rest[j] == "") {
			return rest[j] == ""
		}
		li, lj := strings.ToLower(rest[i]), strings.ToLower(rest[j])
		if li == lj {
			return rest[i] < rest[j]
		}
		return li < lj
	})

	return append(result, rest...)
}

// groupLabels returns the section keys currently rendered, in display order.
func (m *Model) groupLabels() []string {
	labels := make([]string, 0, 4)
	for _, row := range m.rows {
		if row.Type == RowSectionHeader && row.IsUserGroup {
			labels = append(labels, labelToKey(row.Label))
		}
	}
	return labels
}
