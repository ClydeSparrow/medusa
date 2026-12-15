package git

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// fakeSource is an MRSource with canned answers that records each lookup.
type fakeSource struct {
	authored []MergeRequest
	bySource map[string][]MergeRequest
	byIID    map[int]*MergeRequest
	lookups  []string
}

func (f *fakeSource) Authored() []MergeRequest { return f.authored }

func (f *fakeSource) BySourceBranch(branch string) ([]MergeRequest, error) {
	f.lookups = append(f.lookups, "source "+branch)
	return f.bySource[branch], nil
}

func (f *fakeSource) ByIID(iid int) (*MergeRequest, error) {
	f.lookups = append(f.lookups, fmt.Sprintf("iid %d", iid))
	if mr, ok := f.byIID[iid]; ok {
		return mr, nil
	}
	return nil, errors.New("404 Not Found")
}

func openMR(iid int, source, target string) MergeRequest {
	return MergeRequest{IID: iid, SourceBranch: source, TargetBranch: target, State: mrStateOpened}
}

// summary renders a result as "iid:labels" pairs in display order.
func summary(related []RelatedMR) string {
	parts := make([]string, 0, len(related))
	for _, r := range related {
		rc := RepoChecks{MR: &r.MR, Relations: r.Relations, Checkouts: r.Checkouts, BaseMissing: r.BaseMissing}
		parts = append(parts, fmt.Sprintf("%d:%s", r.MR.IID, strings.Join(rc.Labels(), "+")))
	}
	return strings.Join(parts, " ")
}

func collect(t *testing.T, q RelatedQuery, src *fakeSource) string {
	t.Helper()
	if q.DefaultBranch == "" {
		q.DefaultBranch = "master"
	}
	related, err := CollectRelated(q, src)
	if err != nil {
		t.Fatal(err)
	}
	return summary(related)
}

// Breaks if name matching claims a longer ticket number, accepts a separator
// other than - or _, or runs for a workspace whose name is not a ticket key.
func TestShouldMatchTicketNamesOnlyAtTheKeyBoundary(t *testing.T) {
	cases := []struct {
		name, workspace, source string
		expectedOutput          string
	}{
		{"dash suffix", "PE-41406", "PE-41406-pre-rebase", "1:name"},
		{"underscore suffix", "PE-41406", "PE-41406_split", "1:name"},
		{"longer number", "PE-4140", "PE-41406-pre-rebase", ""},
		{"no separator", "PE-41406", "PE-41406x", ""},
		{"free-text name", "profit-rules-CRUD", "profit-rules-CRUD-2", ""},
		{"lobby name with slug", "PE-41406-fix-rounding", "PE-41406_split", "1:name"},
		{"lobby name never claims a longer number", "PE-4140-fix", "PE-41406-pre-rebase", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := &fakeSource{authored: []MergeRequest{openMR(1, tc.source, "master")}}
			got := collect(t, RelatedQuery{Branch: "other", TicketKey: TicketKeyOf(tc.workspace)}, src)
			if got != tc.expectedOutput {
				t.Fatalf("got %q, want %q", got, tc.expectedOutput)
			}
		})
	}
}

// Breaks if a lobby-style name loses its key, or a key is cut out of a longer
// number or a name with no separator after it.
func TestShouldReadTicketKeyFromNamePrefix(t *testing.T) {
	cases := []struct {
		name, workspace, expectedOutput string
	}{
		{"bare key", "PE-41406", "PE-41406"},
		{"dash slug", "PE-1234-fix-rounding", "PE-1234"},
		{"underscore slug", "PE-1234_split", "PE-1234"},
		{"no separator", "PE-1234x", ""},
		{"free text", "profit-rules-CRUD", ""},
		{"lowercase", "pe-1234-fix", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := TicketKeyOf(tc.workspace); got != tc.expectedOutput {
				t.Fatalf("TicketKeyOf(%q) = %q, want %q", tc.workspace, got, tc.expectedOutput)
			}
		})
	}
}

// Breaks if a branch with no authored MR stops looking up a colleague's MR
// from it (rule 1 regressing), or looks one up for a branch never pushed.
func TestShouldFallBackToSourceBranchLookupOnAuthorListMiss(t *testing.T) {
	colleague := openMR(9, "PE-1", "master")
	cases := []struct {
		name           string
		pushed         bool
		expectedOutput string
	}{
		{"pushed", true, "9:branch"},
		{"never pushed", false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := &fakeSource{bySource: map[string][]MergeRequest{"PE-1": {colleague}}}
			if got := collect(t, RelatedQuery{Branch: "PE-1", FallbackLookup: tc.pushed}, src); got != tc.expectedOutput {
				t.Fatalf("got %q, want %q", got, tc.expectedOutput)
			}
		})
	}
}

// Breaks if the stack walk misses either direction — an MR stacked on the
// branch, or the colleague's base the branch targets — or lists them out of
// base-to-top order.
func TestShouldCloseTheStackInBothDirectionsBaseFirst(t *testing.T) {
	src := &fakeSource{
		authored: []MergeRequest{openMR(2, "PE-2", "PE-1"), openMR(3, "PE-3", "PE-2")},
		bySource: map[string][]MergeRequest{"PE-1": {openMR(1, "PE-1", "master")}},
	}

	got := collect(t, RelatedQuery{Branch: "PE-2"}, src)

	expectedOutput := "2:branch+stacked on PE-1+stack base 1:stack base 3:stacked on PE-2"
	if got != expectedOutput {
		t.Fatalf("got %q, want %q", got, expectedOutput)
	}
}

// Breaks if a stacked MR whose base branch has no open MR is not flagged for
// retargeting.
func TestShouldFlagStackedMRWhoseBaseHasNoOpenMR(t *testing.T) {
	src := &fakeSource{authored: []MergeRequest{openMR(3629, "PE-100", "PE-90")}}

	got := collect(t, RelatedQuery{Branch: "PE-100"}, src)

	expectedOutput := "3629:branch+stacked on PE-90+base has no open MR — merged or deleted? retarget"
	if got != expectedOutput || strings.Join(src.lookups, ",") != "source PE-90" {
		t.Fatalf("got %q after lookups %v, want %q", got, src.lookups, expectedOutput)
	}
}

// Breaks if the stack walk is unbounded: a chain of colleagues' bases must
// stop after maxStackDepth lookups, and a cycle must terminate.
func TestShouldCapTheStackWalk(t *testing.T) {
	chain := &fakeSource{authored: []MergeRequest{openMR(100, "b0", "b1")}, bySource: map[string][]MergeRequest{}}
	for i := 1; i < 30; i++ {
		chain.bySource[fmt.Sprintf("b%d", i)] = []MergeRequest{openMR(100+i, fmt.Sprintf("b%d", i), fmt.Sprintf("b%d", i+1))}
	}
	collect(t, RelatedQuery{Branch: "b0"}, chain)
	if len(chain.lookups) != maxStackDepth {
		t.Fatalf("chain made %d lookups, want %d", len(chain.lookups), maxStackDepth)
	}

	cycle := &fakeSource{authored: []MergeRequest{openMR(1, "a", "b"), openMR(2, "b", "a")}}
	if got := collect(t, RelatedQuery{Branch: "a"}, cycle); got != "1:branch+stacked on b+stack base 2:stacked on a+stack base" {
		t.Fatalf("cycle = %q", got)
	}
}

// Breaks if a pin outside the user's open MRs is not looked up by iid, a
// merged pin is dropped instead of shown, or the order of branch, stack,
// name and pin groups changes.
func TestShouldListPinsAfterBranchStackAndNameMatches(t *testing.T) {
	merged := MergeRequest{IID: 50, SourceBranch: "old", TargetBranch: "master", State: "merged"}
	src := &fakeSource{
		authored: []MergeRequest{openMR(30, "PE-7-extra", "master"), openMR(20, "top", "PE-7"), openMR(10, "PE-7", "master")},
		byIID:    map[int]*MergeRequest{50: &merged},
	}

	got := collect(t, RelatedQuery{Branch: "PE-7", TicketKey: "PE-7", Pins: []int{50, 30}}, src)

	expectedOutput := "10:branch+stack base 20:stacked on PE-7 30:name+pinned 50:pinned"
	if got != expectedOutput || strings.Join(src.lookups, ",") != "iid 50" {
		t.Fatalf("got %q after lookups %v, want %q", got, src.lookups, expectedOutput)
	}
}

// Breaks if the user's MR list is read more than once per repo, or a merged
// pin gets a pipeline call or reads as anything but not open.
func TestShouldShareTheAuthorListAcrossWorkspacesOfOneRepo(t *testing.T) {
	calls := map[string]int{}
	original := runGlab
	runGlab = func(_ string, args []string) ([]byte, error) {
		key := strings.Join(args[:3], " ")
		calls[key]++
		switch key {
		case "mr list --author=@me":
			return readGlabFixture(t, "mr_list_author.json"), nil
		case "mr view 77":
			return []byte(`{"iid":77,"state":"merged","source_branch":"gone","target_branch":"master"}`), nil
		}
		return nil, errors.New("exit status 1: No pipeline found.")
	}
	t.Cleanup(func() { runGlab = original })
	src := NewRepoMRSource(t.TempDir())

	src.FetchRelatedChecks("svc", "/wt/a", RelatedQuery{Branch: "PE-200-rule-validation", DefaultBranch: "master"}, false)
	pinned := src.FetchRelatedChecks("svc", "/wt/b", RelatedQuery{Branch: "PE-200", TicketKey: "PE-200", DefaultBranch: "master", Pins: []int{77}}, false)

	if calls["mr list --author=@me"] != 1 || calls["ci get --branch=gone"] != 0 || calls["ci get --branch=PE-200-rule-validation"] != 1 {
		t.Fatalf("calls = %v", calls)
	}
	if last := pinned[len(pinned)-1]; last.State != CheckMRClosed || last.MR.IID != 77 {
		t.Fatalf("pinned = %+v", last)
	}
}
