package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Skowt/medusa/internal/hooks"
)

const postCall = `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"post",` +
	`"arguments":{"kind":"contract","text":"QuoteRate.margin_bps renamed to margin_ppm",` +
	`"files":["protos/quote.proto"]}}}`

// toolResultOf returns the tool result of a single tools/call response and
// whether it was flagged as an error.
func toolResultOf(t *testing.T, responses []map[string]any) (text string, isError bool) {
	t.Helper()
	result := resultOf(t, single(t, responses))
	isError, _ = result["isError"].(bool)
	content, _ := result["content"].([]any)
	if len(content) != 1 {
		t.Fatalf("content = %+v, want one item", result["content"])
	}
	block, _ := content[0].(map[string]any)
	if block["type"] != "text" {
		t.Errorf("content type = %v, want text", block["type"])
	}
	text, _ = block["text"].(string)
	return text, isError
}

// TestCallPostSendsCwdDerivedRequest verifies the whole happy path: the wire
// request carries the journal_post discriminator, the caller's fields, and the
// process's own working directory — which is the workspace identity and is
// deliberately not something the agent can name.
func TestCallPostSendsCwdDerivedRequest(t *testing.T) {
	socket, requests := stubPostServer(t, hooks.JournalPostResponse{OK: true})
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	text, isError := toolResultOf(t, runServer(t, socket, postCall))

	if isError || text != "posted to the group journal" {
		t.Errorf("result text = %q, isError = %v", text, isError)
	}
	select {
	case req := <-requests:
		if req["type"] != hooks.RequestJournalPost {
			t.Errorf("type = %v, want %q", req["type"], hooks.RequestJournalPost)
		}
		if req["cwd"] != cwd {
			t.Errorf("cwd = %v, want the process cwd %q", req["cwd"], cwd)
		}
		if req["kind"] != "contract" || req["text"] != "QuoteRate.margin_bps renamed to margin_ppm" {
			t.Errorf("request = %+v", req)
		}
		files, _ := req["files"].([]any)
		if len(files) != 1 || files[0] != "protos/quote.proto" {
			t.Errorf("files = %v", req["files"])
		}
	case <-time.After(time.Second):
		t.Fatal("medusa never saw the request")
	}
}

// TestCallPostRejectionIsToolError verifies a refusal from Medusa reaches the
// agent as an isError result carrying the reason — a JSON-RPC error would be
// the client's to handle and the agent would never see why it failed.
func TestCallPostRejectionIsToolError(t *testing.T) {
	socket, _ := stubPostServer(t, hooks.JournalPostResponse{Error: "rate limited"})

	text, isError := toolResultOf(t, runServer(t, socket, postCall))

	if !isError || text != "rate limited" {
		t.Errorf("result text = %q, isError = %v, want the reason flagged as an error", text, isError)
	}
}

// TestCallPostWithoutMedusaReportsNotRunning verifies an unreachable socket is
// reported as such, not as a rejection the agent could correct by rewording.
func TestCallPostWithoutMedusaReportsNotRunning(t *testing.T) {
	socket := filepath.Join(shortTempDir(t), "medusa.sock")

	text, isError := toolResultOf(t, runServer(t, socket, postCall))

	if !isError || text != "medusa is not running — entry not recorded" {
		t.Errorf("result text = %q, isError = %v", text, isError)
	}
}

// TestCallUnknownToolIsToolError verifies a tool this server does not expose is
// still answered in-band rather than as a protocol failure.
func TestCallUnknownToolIsToolError(t *testing.T) {
	socket, _ := stubPostServer(t, hooks.JournalPostResponse{OK: true})

	text, isError := toolResultOf(t, runServer(t, socket,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"delete","arguments":{}}}`))

	if !isError || text != "unknown tool: delete" {
		t.Errorf("result text = %q, isError = %v", text, isError)
	}
}

// TestCallPostOversizedEntryIsRefusedWithoutDialing verifies an entry larger
// than the hooks server can read as one line is refused here. Sent, it would
// arrive truncated, fail to parse, and the server would close without
// answering — which is indistinguishable from Medusa not running, so the agent
// was told the wrong thing and had nothing it could act on.
func TestCallPostOversizedEntryIsRefusedWithoutDialing(t *testing.T) {
	socket, requests := stubPostServer(t, hooks.JournalPostResponse{OK: true})
	call := fmt.Sprintf(
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"post","arguments":{"kind":"decision","text":%q}}}`,
		strings.Repeat("x", maxRequestBytes+1))

	text, isError := toolResultOf(t, runServer(t, socket, call))

	if !isError || text != "entry too large — shorten text/files" {
		t.Errorf("result text = %q, isError = %v", text, isError)
	}
	select {
	case req := <-requests:
		t.Errorf("the oversized entry was sent anyway: %+v", req)
	case <-time.After(100 * time.Millisecond):
	}
}
