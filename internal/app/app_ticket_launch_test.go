package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/config"
	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/repoindex"
	"github.com/Skowt/medusa/internal/ui/ticketlaunch"
)

func ticketLaunchConfig() *config.TicketLaunch {
	return &config.TicketLaunch{
		LinkTemplate: "https://jira.example/browse/{key}",
		Prefixes:     []config.TicketPrefix{{Prefix: "PE", Skill: "/implement"}, {Prefix: "TE", Skill: "/triage"}},
	}
}

// commitRepo makes a repo with one commit, so the real create path can
// resolve its base branch.
func commitRepo(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-q", dir},
		{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
}

func keyPress(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code} }

// Breaks if the key extraction stops finding a Jira key in a bare key or a
// link, or invents one from text without a key.
func TestShouldExtractTicketKey(t *testing.T) {
	tests := []struct {
		input          string
		expectedOutput string
	}{
		{input: "PE-42871", expectedOutput: "PE-42871"},
		{input: "https://cargoone.atlassian.net/browse/TE-981?focusedCommentId=1", expectedOutput: "TE-981"},
		{input: "  see ABC2-7 please", expectedOutput: "ABC2-7"},
		{input: "pe-42871 or PE- 1", expectedOutput: ""},
	}
	for _, tc := range tests {
		if got, _ := ticketlaunch.ExtractKey(tc.input); got != tc.expectedOutput {
			t.Errorf("ExtractKey(%q) = %q, want %q", tc.input, got, tc.expectedOutput)
		}
	}
}

// Breaks if the key opens a dialog with no config to drive it instead of
// explaining what to add.
func TestShouldExplainConfigWhenTicketLaunchIsMissing(t *testing.T) {
	a := newLaunchTestApp(t, nil)

	a.Update(messages.ShowTicketLaunch{})

	if a.launch.ticket.Visible() {
		t.Fatal("dialog opened without ticket_launch config")
	}
	if view := a.toast.View(400); !strings.Contains(view, "ticket_launch") {
		t.Fatalf("toast should name the ticket_launch key, got %q", view)
	}
}

// Breaks if Enter stops creating the workspace named after the key from the
// ticked repos in tick order with the chosen profile, stops remembering that
// profile for the prefix, or parks the wrong first prompt.
func TestShouldCreateTicketWorkspaceFromDialogOnEnter(t *testing.T) {
	a := newLaunchTestApp(t, ticketLaunchConfig())
	a.config.UI.LastProfile = "Work" // listed first; TE must still get Support
	a.config.UI.LastProfileByPrefix = map[string]string{"TE": "Support"}
	for _, profile := range []string{"Support", "Work"} {
		if err := os.MkdirAll(filepath.Join(a.config.Paths.ProfilesRoot, profile), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	offer, product := filepath.Join(root, "offer"), filepath.Join(root, "product")
	commitRepo(t, offer)
	commitRepo(t, product)

	a.Update(messages.ShowTicketLaunch{})
	a.Update(repoScanResult{repos: []repoindex.Repo{
		{Path: offer, Label: "services/offer"}, {Path: product, Label: "frontends/product"},
	}})
	a.Update(tea.PasteMsg{Content: "https://jira.example/browse/TE-77"})
	a.Update(keyPress(tea.KeyDown))
	a.Update(keyPress(tea.KeyDown))
	a.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}) // product first
	a.Update(keyPress(tea.KeyUp))
	a.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	_, cmd := a.Update(keyPress(tea.KeyEnter))

	if cmd == nil {
		t.Fatal("Enter produced no create command")
	}
	done, ok := cmd().(messages.WorkspaceFetchDone)
	if !ok {
		t.Fatalf("create command returned %T, want WorkspaceFetchDone", cmd())
	}
	expectedOutput := []data.RepoRef{{Path: product, Name: "product"}, {Path: offer, Name: "offer"}}
	if done.Name != "TE-77" || done.Profile != "Support" || !reflect.DeepEqual(done.Repos, expectedOutput) {
		t.Fatalf("create = name %q profile %q repos %+v; want TE-77, Support, %+v", done.Name, done.Profile, done.Repos, expectedOutput)
	}
	if got := a.launch.prompts["TE-77"]; got != "/triage https://jira.example/browse/TE-77" {
		t.Fatalf("parked first prompt = %q", got)
	}
	if a.config.UI.LastProfileByPrefix["TE"] != "Support" {
		t.Fatalf("profile for TE not remembered: %v", a.config.UI.LastProfileByPrefix)
	}
}

// Breaks if the parked prompt can be taken twice — a second activation of
// the workspace would then launch /implement again.
func TestShouldHandOutFirstPromptOnce(t *testing.T) {
	a := newLaunchTestApp(t, ticketLaunchConfig())
	a.launch.prompts = map[string]string{"PE-1": "/implement x"}

	first, second := a.takeFirstPrompt("PE-1"), a.takeFirstPrompt("PE-1")

	if first != "/implement x" || second != "" {
		t.Fatalf("takes = %q then %q, want the prompt then nothing", first, second)
	}
}
