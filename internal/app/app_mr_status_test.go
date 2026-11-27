package app

import (
	"errors"
	"testing"

	"github.com/Skowt/medusa/internal/git"
)

// Breaks if a repo whose glab call failed lets a greener repo's state stand
// for the row: a failed lookup must read `?`, never green.
func TestShouldShowQuestionMarkWhenAnyRepoLookupFailed(t *testing.T) {
	repos := []git.RepoChecks{
		{Repo: "api", MR: &git.MergeRequest{IID: 1}, State: git.CheckPassed},
		{Repo: "web", MR: &git.MergeRequest{IID: 1834}, State: git.CheckUnknown, Err: errors.New("timeout")},
		{Repo: "docs", State: git.CheckNoMR},
	}

	badge, ok := mrBadge(repos)

	if expectedOutput := "!1834 ? +1"; !ok || badge.Text() != expectedOutput {
		t.Fatalf("badge = %q (ok=%v), want %q", badge.Text(), ok, expectedOutput)
	}
}
