package app

import (
	"github.com/Skowt/medusa/internal/git"
	"github.com/Skowt/medusa/internal/logging"
)

// mrPass is one MR/CI pass off the UI thread. It holds one git.RepoMRSource
// per source repo, so the user's MR list is read once per repo however many
// workspaces use it.
type mrPass struct {
	withThreads bool
	repos       map[string]*passRepo
	order       []string
}

type passRepo struct {
	src           *git.RepoMRSource
	defaultBranch string
}

func newMRPass(withThreads bool) *mrPass {
	return &mrPass{withThreads: withThreads, repos: map[string]*passRepo{}}
}

// repo returns the shared lookups for r's source repo, reading them on
// first use. glab runs in r's worktree, which carries the repo's remotes.
func (p *mrPass) repo(r mrRepo) *passRepo {
	if hit, ok := p.repos[r.key]; ok {
		return hit
	}
	defaultBranch, err := git.GetBaseBranch(r.dir)
	if err != nil {
		logging.Debug("MR status: default branch of %s: %v", r.name, err)
	}
	pr := &passRepo{src: git.NewRepoMRSource(r.dir), defaultBranch: defaultBranch}
	p.repos[r.key] = pr
	p.order = append(p.order, r.key)
	return pr
}

// workspace lists the related MRs of every repo of one workspace. The
// branch's own `--source-branch` fallback runs only for a pushed branch.
func (p *mrPass) workspace(c mrCandidate) []git.RepoChecks {
	var checks []git.RepoChecks
	for _, r := range c.repos {
		pr := p.repo(r)
		q := git.RelatedQuery{
			Branch: r.branch, TicketKey: c.ticketKey, DefaultBranch: pr.defaultBranch,
			Pins: r.pins, FallbackLookup: git.HasUpstream(r.dir, r.branch),
		}
		for _, rc := range pr.src.FetchRelatedChecks(r.name, r.dir, q, p.withThreads) {
			if rc.Err != nil {
				logging.Debug("MR status: %s on %s: %v", r.name, rc.Branch, rc.Err)
			}
			checks = append(checks, rc)
		}
	}
	return checks
}

// calls is the number of glab calls the pass made.
func (p *mrPass) calls() int {
	total := 0
	for _, key := range p.order {
		total += p.repos[key].src.Calls()
	}
	return total
}
