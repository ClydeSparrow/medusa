package mrmonitor

import (
	"fmt"

	"github.com/Skowt/medusa/internal/git"
)

// finishedJobStatuses count as done in the running progress.
var finishedJobStatuses = map[string]bool{"success": true, "failed": true, "canceled": true}

// uncountedJobStatuses never run on their own, so they are not in the total.
var uncountedJobStatuses = map[string]bool{"manual": true, "skipped": true}

// FailedJobName names the job to blame: the first failure that is not allowed
// to fail, else the first failure.
func FailedJobName(p *git.Pipeline) string {
	if p == nil {
		return ""
	}
	fallback := ""
	for _, j := range p.Jobs {
		if !j.Failed() {
			continue
		}
		if !j.AllowFailure {
			return j.Name
		}
		if fallback == "" {
			fallback = j.Name
		}
	}
	return fallback
}

// RunningProgress is "<running job> <done>/<total>", e.g. "build 4/9".
func RunningProgress(p *git.Pipeline) string {
	if p == nil || len(p.Jobs) == 0 {
		return ""
	}
	running, done, total := "", 0, 0
	for _, j := range p.Jobs {
		if uncountedJobStatuses[j.Status] {
			continue
		}
		total++
		if finishedJobStatuses[j.Status] {
			done++
		}
		if running == "" && j.Status == "running" {
			running = j.Name
		}
	}
	return fmt.Sprintf("%s %d/%d", running, done, total)
}
