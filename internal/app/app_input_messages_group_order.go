package app

// renameGroupOrder returns order with oldLabel relabelled, preserving position.
func renameGroupOrder(order []string, oldLabel, newLabel string) []string {
	for i, label := range order {
		if label == oldLabel {
			order[i] = newLabel
		}
	}
	return order
}

// removeGroupOrder returns order without label.
func removeGroupOrder(order []string, label string) []string {
	kept := order[:0]
	for _, l := range order {
		if l != label {
			kept = append(kept, l)
		}
	}
	return kept
}
