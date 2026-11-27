package data

import "slices"

// PinMR pins iid to repo. It reports false when it was already pinned.
func (w *Workspace) PinMR(repo string, iid int) bool {
	if slices.Contains(w.PinnedMRs[repo], iid) {
		return false
	}
	if w.PinnedMRs == nil {
		w.PinnedMRs = map[string][]int{}
	}
	w.PinnedMRs[repo] = append(w.PinnedMRs[repo], iid)
	return true
}

// UnpinMR removes the pin. It reports false when iid was not pinned.
func (w *Workspace) UnpinMR(repo string, iid int) bool {
	pins := w.PinnedMRs[repo]
	i := slices.Index(pins, iid)
	if i < 0 {
		return false
	}
	pins = slices.Delete(slices.Clone(pins), i, i+1)
	if len(pins) == 0 {
		delete(w.PinnedMRs, repo)
		return true
	}
	w.PinnedMRs[repo] = pins
	return true
}
