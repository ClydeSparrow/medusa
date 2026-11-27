package checks

func (o *Overlay) updateSummary(key string) Action {
	switch key {
	case "esc", "q":
		o.Hide()
		return Action{Kind: ActionClose}
	case "j", "down":
		o.jobCursor = clamp(o.jobCursor+1, len(o.jobs))
	case "k", "up":
		o.jobCursor = clamp(o.jobCursor-1, len(o.jobs))
	case "s":
		return o.sendJob()
	case "t":
		return o.openThreadPicker()
	case "o":
		return o.openMR()
	case "r":
		o.loading = true
		return Action{Kind: ActionRefresh}
	}
	return Action{}
}

// sendJob picks the selected job when it failed, else the only failed job.
func (o *Overlay) sendJob() Action {
	if o.jobCursor < len(o.jobs) && o.jobs[o.jobCursor].Job.Failed() {
		return Action{Kind: ActionSendJob, Job: o.jobs[o.jobCursor]}
	}
	var failed []JobRef
	for _, j := range o.jobs {
		if j.Job.Failed() {
			failed = append(failed, j)
		}
	}
	switch len(failed) {
	case 0:
		o.note = "No failed job to send"
	case 1:
		return Action{Kind: ActionSendJob, Job: failed[0]}
	default:
		o.note = "Select a failed job with j/k first"
	}
	return Action{}
}

func (o *Overlay) openThreadPicker() Action {
	if len(o.threads) == 0 {
		o.note = "No unresolved threads"
		return Action{}
	}
	o.mode, o.scroll = ModeThreads, 0
	return Action{}
}

// openMR opens the MR of the selected job's repo, or the first MR found.
func (o *Overlay) openMR() Action {
	if o.jobCursor < len(o.jobs) && o.jobs[o.jobCursor].Repo.MR != nil {
		return Action{Kind: ActionOpenMR, URL: o.jobs[o.jobCursor].Repo.MR.WebURL}
	}
	for _, r := range o.repos {
		if r.MR != nil && r.MR.WebURL != "" {
			return Action{Kind: ActionOpenMR, URL: r.MR.WebURL}
		}
	}
	o.note = "No open MR"
	return Action{}
}

func (o *Overlay) updateThreads(key string) Action {
	switch key {
	case "esc":
		o.mode = ModeSummary
	case "j", "down":
		o.threadCursor = clamp(o.threadCursor+1, len(o.threads))
	case "k", "up":
		o.threadCursor = clamp(o.threadCursor-1, len(o.threads))
	case "space", " ", "x":
		o.picked[o.threadCursor] = !o.picked[o.threadCursor]
	case "a":
		o.toggleAllThreads()
	case "enter":
		return o.previewThreads()
	}
	return Action{}
}

// toggleAllThreads picks every thread, or clears them when all are picked.
func (o *Overlay) toggleAllThreads() {
	all := len(o.PickedThreads()) == len(o.threads)
	for i := range o.threads {
		o.picked[i] = !all
	}
}

func (o *Overlay) previewThreads() Action {
	picked := o.PickedThreads()
	if len(picked) == 0 {
		o.note = "Pick at least one thread with space"
		return Action{}
	}
	return Action{Kind: ActionPreviewThreads, Threads: picked}
}

// PickedThreads returns the picked threads in display order.
func (o *Overlay) PickedThreads() []ThreadRef {
	var picked []ThreadRef
	for i, t := range o.threads {
		if o.picked[i] {
			picked = append(picked, t)
		}
	}
	return picked
}

func (o *Overlay) updatePreview(key string) Action {
	switch key {
	case "esc":
		o.mode = o.previewFrom
	case "j", "down":
		o.scroll++
	case "k", "up":
		o.scroll = max(o.scroll-1, 0)
	case "enter":
		return Action{Kind: ActionPaste}
	}
	return Action{}
}
