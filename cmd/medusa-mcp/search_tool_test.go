package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Skowt/medusa/internal/hooks"
)

const searchCall = `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"search",` +
	`"arguments":{"query":"margin","kind":"system","since":"2025-01-31","limit":5}}}`

// TestServeToolsListDescribesSearchTool verifies search is advertised with no
// required field, so a kind-only or since-only search is callable, and with
// system among its kinds, which post refuses but search returns.
func TestServeToolsListDescribesSearchTool(t *testing.T) {
	tool := listedTool(t, searchToolName)

	schema, _ := tool["inputSchema"].(map[string]any)
	if required, ok := schema["required"]; ok {
		t.Errorf("required = %v, want none", required)
	}
	props, _ := schema["properties"].(map[string]any)
	kind, _ := props["kind"].(map[string]any)
	enum, _ := kind["enum"].([]any)
	var kinds []string
	for _, v := range enum {
		name, _ := v.(string)
		kinds = append(kinds, name)
	}
	if !strings.Contains(strings.Join(kinds, ","), "system") {
		t.Errorf("kind enum = %v, want system included", kinds)
	}
}

// TestCallSearchSendsCwdDerivedRequest verifies the wire request carries the
// journal_search discriminator, the caller's filters and the process cwd, and
// that the matches come back as a normal result.
func TestCallSearchSendsCwdDerivedRequest(t *testing.T) {
	socket, requests := stubPostServer(t, hooks.JournalSearchResponse{Text: "1 matching entry"})
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	text, isError := toolResultOf(t, runServer(t, socket, searchCall))

	if isError || text != "1 matching entry" {
		t.Errorf("result text = %q, isError = %v", text, isError)
	}
	select {
	case req := <-requests:
		if req["type"] != hooks.RequestJournalSearch || req["cwd"] != cwd {
			t.Errorf("type/cwd = %v/%v, want %q/%q", req["type"], req["cwd"], hooks.RequestJournalSearch, cwd)
		}
		if req["query"] != "margin" || req["kind"] != "system" || req["since"] != "2025-01-31" || req["limit"] != float64(5) {
			t.Errorf("request = %+v", req)
		}
	case <-time.After(time.Second):
		t.Fatal("medusa never saw the request")
	}
}

// TestCallSearchRefusalIsToolError verifies a refusal reaches the agent as an
// isError result, so it corrects the call instead of reading it as matches.
func TestCallSearchRefusalIsToolError(t *testing.T) {
	socket, _ := stubPostServer(t, hooks.JournalSearchResponse{Error: "unknown kind"})

	text, isError := toolResultOf(t, runServer(t, socket, searchCall))

	if !isError || text != "unknown kind" {
		t.Errorf("result text = %q, isError = %v", text, isError)
	}
}
