package center

import (
	"testing"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/messages"
)

// Breaks if a first launch loses its prompt, or if a restored tab (medusa
// restart, reattach of a dead session) launches with one: the prompt ran
// once already, and /implement must not run again.
func TestShouldCarryFirstPromptOnFirstLaunchOnly(t *testing.T) {
	const prompt = "/cargo-ai-utils:implement https://jira.example/browse/PE-1"
	first, sessionID := launchSpec(messages.LaunchAgent{Assistant: "claude", FirstPrompt: prompt}).agentOptions()
	if first.FirstPrompt != prompt || first.Resume || sessionID == "" {
		t.Fatalf("first launch: prompt=%q resume=%v session=%q; want the prompt on a fresh session", first.FirstPrompt, first.Resume, sessionID)
	}

	tab := data.TabInfo{Assistant: "claude", Name: "claude", SessionName: "s", ClaudeSessionID: sessionID}
	restored, _ := restoredSpec(tab, tab.SessionName, true).agentOptions()

	if restored.FirstPrompt != "" || !restored.Resume {
		t.Fatalf("restored tab: prompt=%q resume=%v; want no prompt and a resume", restored.FirstPrompt, restored.Resume)
	}
}
