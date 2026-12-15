package center

import (
	"os"
	"testing"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/messages"
)

// Breaks if a first launch loses its prompt, or if a restored tab (medusa
// restart, reattach of a dead session) launches with one: the prompt ran
// once already, and /implement must not run again.
func TestShouldCarryFirstPromptOnFirstLaunchOnly(t *testing.T) {
	const prompt = "/cargo-ai-utils:implement https://jira.example/browse/PE-1"
	launch := launchTabOptions(messages.LaunchAgent{Assistant: "claude", FirstPrompt: prompt}).forAssistant("claude")
	first, sessionID := launch.withSession("claude", "")
	cleanup, err := attachFirstPrompt(&first, launch.FirstPrompt)
	if err != nil {
		t.Fatalf("attachFirstPrompt: %v", err)
	}
	t.Cleanup(cleanup)
	written, err := os.ReadFile(first.InitialPromptFile)
	if err != nil || string(written) != prompt || first.Resume || sessionID == "" {
		t.Fatalf("first launch: file=%q (%v) resume=%v session=%q; want the prompt on a fresh session", written, err, first.Resume, sessionID)
	}

	info := data.TabInfo{Assistant: "claude", Name: "claude", SessionName: "s", ClaudeSessionID: sessionID}
	restoredOpts := agentTabOptionsFromTabInfo(info)
	restored, _ := restoredOpts.withSession("claude", info.ClaudeSessionID)
	if _, err := attachFirstPrompt(&restored, restoredOpts.FirstPrompt); err != nil {
		t.Fatalf("attachFirstPrompt: %v", err)
	}
	if restored.InitialPromptFile != "" || !restored.Resume {
		t.Fatalf("restored tab: prompt file=%q resume=%v; want no prompt and a resume", restored.InitialPromptFile, restored.Resume)
	}
}

// Breaks if a failed launch leaves the prompt file behind: the agent command
// that would delete it never ran.
func TestShouldRemovePromptFileWhenLaunchFails(t *testing.T) {
	opts, _ := agentTabOptions{}.withSession("claude", "")
	cleanup, err := attachFirstPrompt(&opts, "hello")
	if err != nil {
		t.Fatalf("attachFirstPrompt: %v", err)
	}
	cleanup()
	if _, err := os.Stat(opts.InitialPromptFile); !os.IsNotExist(err) {
		t.Fatalf("prompt file %q still exists after cleanup (stat err %v)", opts.InitialPromptFile, err)
	}
}
