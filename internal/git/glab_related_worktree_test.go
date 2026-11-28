package git

import "testing"

// Breaks if rule 5 stops listing a checked-out branch's MR, drops its label,
// fails to merge labels when another rule finds the same MR, or stops
// seeding the stack closure from it.
func TestShouldListMRsOfBranchesCheckedOutInTheWorkspace(t *testing.T) {
	fixes := Checkout{Branch: "fix", Label: WorktreeLabel("repo-fixes")}
	cases := []struct {
		name           string
		authored       []MergeRequest
		query          RelatedQuery
		expectedOutput string
	}{
		{
			name:           "worktree branch listed after the branch MR",
			authored:       []MergeRequest{openMR(90, "fix", "master"), openMR(88, "ws", "master")},
			query:          RelatedQuery{Branch: "ws", Checkouts: []Checkout{fixes}},
			expectedOutput: "88:branch 90:worktree repo-fixes",
		},
		{
			name:           "own worktree on another branch",
			authored:       []MergeRequest{openMR(7, "other", "master")},
			query:          RelatedQuery{Branch: "ws", Checkouts: []Checkout{{Branch: "other", Label: CheckedOutLabel}}},
			expectedOutput: "7:checked out",
		},
		{
			name:           "same MR from rule 1 merges labels",
			authored:       []MergeRequest{openMR(88, "ws", "master")},
			query:          RelatedQuery{Branch: "ws", Checkouts: []Checkout{{Branch: "ws", Label: CheckedOutLabel}}},
			expectedOutput: "88:branch+checked out",
		},
		{
			name:           "worktree branch seeds the stack",
			authored:       []MergeRequest{openMR(91, "fix-2", "fix"), openMR(90, "fix", "master")},
			query:          RelatedQuery{Branch: "ws", Checkouts: []Checkout{fixes}},
			expectedOutput: "90:worktree repo-fixes+stack base 91:stacked on fix",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := collect(t, tc.query, &fakeSource{authored: tc.authored}); got != tc.expectedOutput {
				t.Fatalf("got %q, want %q", got, tc.expectedOutput)
			}
		})
	}
}

// Breaks if a checked-out branch with no authored MR is looked up although
// it was never pushed, which would cost a glab call per local branch.
func TestShouldLookUpACheckedOutBranchOnlyWhenPushed(t *testing.T) {
	colleague := openMR(9, "fix", "master")
	for _, pushed := range []bool{true, false} {
		src := &fakeSource{bySource: map[string][]MergeRequest{"fix": {colleague}}}
		q := RelatedQuery{Branch: "ws", Checkouts: []Checkout{{Branch: "fix", Label: CheckedOutLabel, FallbackLookup: pushed}}}
		got := collect(t, q, src)
		if (got == "9:checked out") != pushed || (len(src.lookups) == 1) != pushed {
			t.Fatalf("pushed=%v: got %q after lookups %v", pushed, got, src.lookups)
		}
	}
}
