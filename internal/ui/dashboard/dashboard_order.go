package dashboard

import (
	"sort"
	"strings"
)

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
