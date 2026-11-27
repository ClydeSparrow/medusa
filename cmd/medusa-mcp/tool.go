package main

import (
	"encoding/json"
	"os"

	"github.com/Skowt/medusa/internal/hooks"
)

// postToolName names the write tool. Claude Code namespaces tools per server,
// so the agent sees it as mcp__medusa__post.
const postToolName = "post"

// postToolDescription is agent-facing prompt text: it is the only thing telling
// an agent when posting is worth doing, so it names the three kinds and the
// one-sentence shape rather than describing the mechanism.
const postToolDescription = "Post a one-line entry to this workspace group's shared journal. " +
	"Siblings working other tickets in the same group see it on their next prompt. " +
	"Post when you change a contract or interface others may consume (kind=contract), " +
	"settle a design decision (kind=decision), or learn something siblings must know (kind=heads-up). " +
	"Keep text one sentence; name exact symbols/paths."

// The schema's limits mirror the ones Medusa enforces on the far side of the
// socket (internal/app/app_journal_post.go). They are duplicated because a cmd
// binary cannot import internal/app, and they are advisory here: the server
// remains the authority, and its rejection reaches the agent as an isError.
const (
	maxTextLength = 500
	maxFileItems  = 8
)

// maxRequestBytes bounds the marshaled request this bridge is willing to send.
// The hooks server reads one line bounded at 64 KB, and a longer one arrives
// truncated: the JSON no longer parses, the server closes without answering,
// and the round trip is indistinguishable here from Medusa not running — so an
// oversized entry would be reported to the agent as "medusa is not running",
// which is both wrong and not something the agent can act on. Checking the
// size before dialing turns that into the refusal it actually is. The bound is
// half the server's frame, since the schema's own limits leave no legitimate
// request anywhere near either.
const maxRequestBytes = 32 << 10

// postToolArguments is the caller-supplied half of a post. Nothing identifying
// who is posting appears here by design.
//
// The working directory is the workspace identity, for post and search alike.
// Claude Code spawns a stdio MCP server in the project directory, and Medusa
// resolves the workspace, group and ticket from it — so an agent cannot file
// an entry under a sibling's name. Accepting a cwd argument would hand that
// away, and the journal is a trusted input channel into every session in the
// group, which makes it a security decision rather than an ergonomic one.
type postToolArguments struct {
	Kind  string   `json:"kind"`
	Text  string   `json:"text"`
	Files []string `json:"files"`
}

// toolsListResult advertises both tools.
func toolsListResult() map[string]any {
	return map[string]any{"tools": []any{
		map[string]any{
			"name":        postToolName,
			"description": postToolDescription,
			"inputSchema": postInputSchema(),
		},
		map[string]any{
			"name":        searchToolName,
			"description": searchToolDescription,
			"inputSchema": searchInputSchema(),
		},
	}}
}

func postInputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"kind": map[string]any{
				"type":        "string",
				"enum":        []string{"decision", "contract", "heads-up"},
				"description": "What kind of entry this is.",
			},
			"text": map[string]any{
				"type":        "string",
				"maxLength":   maxTextLength,
				"description": "One sentence, naming the exact symbols or paths involved.",
			},
			"files": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"maxItems":    maxFileItems,
				"description": "Optional paths the entry is about.",
			},
		},
		"required": []string{"kind", "text"},
	}
}

// callTool runs one tools/call and renders its outcome as an MCP tool result.
func callTool(params json.RawMessage, socket string) map[string]any {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return toolError("malformed tool call")
	}
	switch p.Name {
	case postToolName:
		return callPost(p.Arguments, socket)
	case searchToolName:
		return callSearch(p.Arguments, socket)
	default:
		return toolError("unknown tool: " + p.Name)
	}
}

// callPost files one journal entry.
func callPost(arguments json.RawMessage, socket string) map[string]any {
	var args postToolArguments
	if err := decodeArguments(arguments, &args); err != nil {
		return toolError("malformed tool call")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return toolError("cannot determine the working directory")
	}
	req := hooks.JournalPostRequest{Cwd: cwd, Kind: args.Kind, Text: args.Text, Files: args.Files}
	if oversizedRequest(req) {
		return toolError("entry too large — shorten text/files")
	}
	resp, reachable := hooks.PostJournalEntry(socket, req)
	if !reachable {
		return toolError("medusa is not running — entry not recorded")
	}
	if !resp.OK {
		if resp.Error == "" {
			return toolError("entry rejected")
		}
		return toolError(resp.Error)
	}
	return toolResult("posted to the group journal", false)
}

// decodeArguments unmarshals a call's arguments into dst. Absent arguments
// leave dst zero, so the server — not a decode error — says what is missing.
func decodeArguments(arguments json.RawMessage, dst any) error {
	if len(arguments) == 0 {
		return nil
	}
	return json.Unmarshal(arguments, dst)
}

// oversizedRequest reports whether req would exceed what the hooks server can
// read as one line. A request that fails to marshal counts as oversized: it
// cannot be sent either, and the send would report the wrong reason.
func oversizedRequest(req any) bool {
	buf, err := json.Marshal(req)
	return err != nil || len(buf) > maxRequestBytes
}

// toolResult renders one MCP tool result. A refused entry is an isError result,
// never a JSON-RPC error: a protocol error is the client's to handle and the
// agent never sees it, whereas the isError text lands in the conversation,
// which is the only way the agent learns to correct the call.
func toolResult(text string, isError bool) map[string]any {
	out := map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}}
	if isError {
		out["isError"] = true
	}
	return out
}

func toolError(text string) map[string]any {
	return toolResult(text, true)
}
