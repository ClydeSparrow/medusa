package data

// legacySortKeyStride matches the drag-and-drop reorder stride
// (sortKeyStride in internal/app), so a migrated position leaves room for a
// later drop between two neighbors just as a dragged one does.
const legacySortKeyStride = 10

// legacyOrderField captures the `order` key written by the retired J/K manual
// ordering (1-based position within the sidebar section; 0 = never moved).
// It is read once on load and never written back: SortKey replaced it.
type legacyOrderField struct {
	LegacyOrder int `json:"order,omitempty"`
}

// migrateLegacyOrder carries a J/K position over to SortKey when the
// workspace has never been placed by drag-and-drop, so a sidebar the user
// arranged before the switch keeps its order. A stored SortKey always wins.
func migrateLegacyOrder(sortKey, legacyOrder int) int {
	if sortKey != 0 || legacyOrder <= 0 {
		return sortKey
	}
	return legacyOrder * legacySortKeyStride
}
