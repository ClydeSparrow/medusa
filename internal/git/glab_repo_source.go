package git

// RepoMRSource is one repo's MR lookups for one poll pass. The authored list
// is read once and shared by every workspace using the repo; branch, iid,
// pipeline and thread lookups are memoised, so an MR shown under two
// workspaces costs its calls once. Not safe for concurrent use: a pass runs
// in one goroutine.
type RepoMRSource struct {
	dir       string
	authored  []MergeRequest
	err       error
	bySource  map[string]lookup[[]MergeRequest]
	byIID     map[int]lookup[*MergeRequest]
	pipelines map[string]lookup[*Pipeline]
	threads   map[int]lookup[[]Discussion]
	calls     int
}

type lookup[T any] struct {
	value T
	err   error
}

// NewRepoMRSource reads the user's open MRs in the repo checked out at dir.
// A failed read is kept and makes every workspace repo on it unknown.
func NewRepoMRSource(dir string) *RepoMRSource {
	s := &RepoMRSource{
		dir:       dir,
		bySource:  map[string]lookup[[]MergeRequest]{},
		byIID:     map[int]lookup[*MergeRequest]{},
		pipelines: map[string]lookup[*Pipeline]{},
		threads:   map[int]lookup[[]Discussion]{},
	}
	out, err := s.run(glabAuthoredMRsArgs())
	if err == nil {
		s.authored, err = ParseMRList(out)
	}
	s.err = err
	return s
}

// Calls is the number of glab calls this source has made.
func (s *RepoMRSource) Calls() int { return s.calls }

func (s *RepoMRSource) run(args []string) ([]byte, error) {
	s.calls++
	return runGlab(s.dir, args)
}

// Authored is the user's open MRs in the repo.
func (s *RepoMRSource) Authored() []MergeRequest { return s.authored }

// BySourceBranch lists the open MRs from branch, whoever opened them.
func (s *RepoMRSource) BySourceBranch(branch string) ([]MergeRequest, error) {
	if hit, ok := s.bySource[branch]; ok {
		return hit.value, hit.err
	}
	out, err := s.run(glabOpenMRArgs(branch))
	var mrs []MergeRequest
	if err == nil {
		mrs, err = ParseMRList(out)
	}
	s.bySource[branch] = lookup[[]MergeRequest]{mrs, err}
	return mrs, err
}

// ByIID looks up one MR in any state.
func (s *RepoMRSource) ByIID(iid int) (*MergeRequest, error) {
	if hit, ok := s.byIID[iid]; ok {
		return hit.value, hit.err
	}
	out, err := s.run(glabMRViewArgs(iid))
	var mr *MergeRequest
	if err == nil {
		mr, err = ParseMRView(out)
	}
	s.byIID[iid] = lookup[*MergeRequest]{mr, err}
	return mr, err
}

func (s *RepoMRSource) pipeline(branch string) (*Pipeline, error) {
	if hit, ok := s.pipelines[branch]; ok {
		return hit.value, hit.err
	}
	s.calls++
	p, err := fetchPipeline(s.dir, branch)
	s.pipelines[branch] = lookup[*Pipeline]{p, err}
	return p, err
}

func (s *RepoMRSource) unresolvedThreads(iid int) ([]Discussion, error) {
	if hit, ok := s.threads[iid]; ok {
		return hit.value, hit.err
	}
	s.calls++
	d, err := fetchThreads(s.dir, iid)
	s.threads[iid] = lookup[[]Discussion]{d, err}
	return d, err
}

// FetchRelatedChecks lists the related MRs of one workspace repo with their
// pipelines, plus open threads when withThreads is set. A repo with none
// gets one CheckNoMR entry; any failed lookup yields CheckUnknown with Err,
// never an older green.
func (s *RepoMRSource) FetchRelatedChecks(repo, dir string, q RelatedQuery, withThreads bool) []RepoChecks {
	base := RepoChecks{Repo: repo, Dir: dir, Branch: q.Branch}
	if s.err != nil {
		return []RepoChecks{base.failed(s.err)}
	}
	related, err := CollectRelated(q, s)
	if err != nil {
		return []RepoChecks{base.failed(err)}
	}
	if len(related) == 0 {
		return []RepoChecks{base}
	}
	out := make([]RepoChecks, 0, len(related))
	for _, r := range related {
		out = append(out, s.mrChecks(base, r, withThreads))
	}
	return out
}

func (s *RepoMRSource) mrChecks(base RepoChecks, r RelatedMR, withThreads bool) RepoChecks {
	mr := r.MR
	rc := base
	rc.MR, rc.Relations, rc.Checkouts, rc.BaseMissing = &mr, r.Relations, r.Checkouts, r.BaseMissing
	if mr.SourceBranch != "" {
		rc.Branch = mr.SourceBranch
	}
	switch {
	case r.Err != nil:
		return rc.failed(r.Err)
	case !mr.Open():
		rc.State = CheckMRClosed
		return rc
	}
	var err error
	if rc.Pipeline, err = s.pipeline(rc.Branch); err != nil {
		return rc.failed(err)
	}
	rc.State = PipelineState(rc.Pipeline)
	if withThreads {
		if rc.Threads, err = s.unresolvedThreads(mr.IID); err != nil {
			return rc.failed(err)
		}
		rc.ThreadsLoaded = true
	}
	return rc
}
