package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Skowt/medusa/internal/hooks"
)

// shortTempDir keeps socket paths inside the ~104 byte sun_path limit, which
// the default temp dir on macOS blows past. Same reason as internal/hooks.
func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "medusa-mcp-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// stubPostServer stands in for the Medusa hooks socket, answering every line
// with resp and publishing what it was sent. resp is a post or search response.
func stubPostServer(t *testing.T, resp any) (socket string, requests chan map[string]any) {
	t.Helper()
	socket = filepath.Join(shortTempDir(t), "medusa.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	requests = make(chan map[string]any, 4)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				line, _ := bufio.NewReader(conn).ReadString('\n')
				var m map[string]any
				_ = json.Unmarshal([]byte(line), &m)
				requests <- m
				out, _ := json.Marshal(resp)
				_, _ = conn.Write(append(out, '\n'))
			}()
		}
	}()
	return socket, requests
}

// runServer drives serve over in-memory buffers and decodes the response lines
// it wrote. EOF on the reader is what ends the loop, so this returns only once
// the whole session has been handled.
func runServer(t *testing.T, socket string, lines ...string) []map[string]any {
	t.Helper()
	var out bytes.Buffer
	serve(strings.NewReader(strings.Join(lines, "\n")+"\n"), &out, socket)

	var decoded []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("response is not valid JSON: %v (%q)", err, line)
		}
		decoded = append(decoded, m)
	}
	return decoded
}

// single asserts exactly one response came back and returns it.
func single(t *testing.T, responses []map[string]any) map[string]any {
	t.Helper()
	if len(responses) != 1 {
		t.Fatalf("responses = %d, want 1: %+v", len(responses), responses)
	}
	return responses[0]
}

// resultOf returns the result member, failing when the response carried a
// JSON-RPC error instead.
func resultOf(t *testing.T, resp map[string]any) map[string]any {
	t.Helper()
	if e, ok := resp["error"]; ok {
		t.Fatalf("unexpected JSON-RPC error: %+v", e)
	}
	result, ok := resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("result missing or not an object: %+v", resp)
	}
	return result
}

// TestServeInitializeEchoesProtocolVersion verifies the handshake answers with
// the client's own version rather than this server's floor.
func TestServeInitializeEchoesProtocolVersion(t *testing.T) {
	responses := runServer(t, "/nonexistent.sock",
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2077-01-01","capabilities":{}}}`)

	result := resultOf(t, single(t, responses))
	if result["protocolVersion"] != "2077-01-01" {
		t.Errorf("protocolVersion = %v, want the client's own", result["protocolVersion"])
	}
	caps, _ := result["capabilities"].(map[string]any)
	if _, ok := caps["tools"]; !ok {
		t.Errorf("capabilities missing tools: %+v", result["capabilities"])
	}
	info, _ := result["serverInfo"].(map[string]any)
	if info["name"] != "medusa" || info["version"] == "" {
		t.Errorf("serverInfo = %+v", info)
	}
	// Instructions reach every session's system prompt; tool descriptions may
	// be deferred, so this is where the agent learns both tools exist.
	instructions, _ := result["instructions"].(string)
	if !strings.Contains(instructions, "post") || !strings.Contains(instructions, "search") {
		t.Errorf("instructions = %q, want both tools named", instructions)
	}
}

// TestServeInitializeDefaultsProtocolVersion verifies a client that names no
// version still gets a complete handshake.
func TestServeInitializeDefaultsProtocolVersion(t *testing.T) {
	responses := runServer(t, "/nonexistent.sock", `{"jsonrpc":"2.0","id":1,"method":"initialize"}`)

	if got := resultOf(t, single(t, responses))["protocolVersion"]; got != defaultProtocolVersion {
		t.Errorf("protocolVersion = %v, want %q", got, defaultProtocolVersion)
	}
}

// listedTool returns the advertised tool called name.
func listedTool(t *testing.T, name string) map[string]any {
	t.Helper()
	responses := runServer(t, "/nonexistent.sock", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	tools, _ := resultOf(t, single(t, responses))["tools"].([]any)
	for _, entry := range tools {
		if tool, _ := entry.(map[string]any); tool["name"] == name {
			return tool
		}
	}
	t.Fatalf("tools/list has no %q tool: %+v", name, tools)
	return nil
}

// TestServeToolsListDescribesPostTool verifies the advertised schema carries
// the kind enum, which is the only thing telling an agent which kinds exist.
func TestServeToolsListDescribesPostTool(t *testing.T) {
	tool := listedTool(t, postToolName)

	description, _ := tool["description"].(string)
	if !strings.Contains(description, "shared journal") {
		t.Errorf("description = %v", tool["description"])
	}
	schema, _ := tool["inputSchema"].(map[string]any)
	props, _ := schema["properties"].(map[string]any)
	kind, _ := props["kind"].(map[string]any)
	enum, _ := kind["enum"].([]any)
	var kinds []string
	for _, v := range enum {
		name, _ := v.(string)
		kinds = append(kinds, name)
	}
	if strings.Join(kinds, ",") != "decision,contract,heads-up" {
		t.Errorf("kind enum = %v", kinds)
	}
	required, _ := schema["required"].([]any)
	if len(required) != 2 || required[0] != "kind" || required[1] != "text" {
		t.Errorf("required = %v", required)
	}
}

// TestServeNotificationProducesNoOutput verifies notifications/initialized and
// its kind are consumed silently: answering one desynchronizes the client.
func TestServeNotificationProducesNoOutput(t *testing.T) {
	responses := runServer(t, "/nonexistent.sock",
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`)

	if len(responses) != 0 {
		t.Errorf("notifications produced output: %+v", responses)
	}
}

// TestServeUnknownMethodIsMethodNotFound verifies a method this server does not
// implement gets the protocol error, not silence.
func TestServeUnknownMethodIsMethodNotFound(t *testing.T) {
	responses := runServer(t, "/nonexistent.sock", `{"jsonrpc":"2.0","id":7,"method":"resources/list"}`)

	resp := single(t, responses)
	if resp["id"] != float64(7) {
		t.Errorf("id = %v, want 7", resp["id"])
	}
	rpcErr, _ := resp["error"].(map[string]any)
	if rpcErr["code"] != float64(codeMethodNotFound) {
		t.Errorf("error = %+v, want code %d", rpcErr, codeMethodNotFound)
	}
}

// TestServeMalformedLineIsParseError verifies an unparseable line is answered
// with a null id — the id it may have carried is exactly what could not be read
// — and that the loop keeps going afterwards.
func TestServeMalformedLineIsParseError(t *testing.T) {
	responses := runServer(t, "/nonexistent.sock",
		`{not json`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`)

	if len(responses) != 2 {
		t.Fatalf("responses = %d, want 2: %+v", len(responses), responses)
	}
	if id, ok := responses[0]["id"]; !ok || id != nil {
		t.Errorf("id = %v (present=%v), want null", id, ok)
	}
	rpcErr, _ := responses[0]["error"].(map[string]any)
	if rpcErr["code"] != float64(codeParseError) {
		t.Errorf("error = %+v, want code %d", rpcErr, codeParseError)
	}
	if _, ok := responses[1]["result"]; !ok {
		t.Errorf("server stopped serving after a malformed line: %+v", responses[1])
	}
}

// TestServeSurvivesASlowStubServer is a guard that the stub used by the
// tools/call tests answers within the client's read deadline, so a failure
// there means the bridge, not the fixture.
func TestServeSurvivesASlowStubServer(t *testing.T) {
	socket, _ := stubPostServer(t, hooks.JournalPostResponse{OK: true})
	start := time.Now()
	runServer(t, socket, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"post","arguments":{"kind":"decision","text":"x"}}}`)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("round trip took %v", elapsed)
	}
}

// TestServeAnswersManyLargeRequests verifies the input bound is per line and
// not a lifetime budget: a long session of large-but-legal requests must all be
// answered. A cumulative cap ended the loop silently partway through, costing
// the agent its journal tool for the rest of the session — and the total here
// is deliberately larger than that cap was.
func TestServeAnswersManyLargeRequests(t *testing.T) {
	const calls, pad = 320, 60000
	lines := make([]string, calls)
	for i := range lines {
		lines[i] = fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/list","pad":%q}`,
			i+1, strings.Repeat("x", pad))
	}
	if total := calls * pad; total <= 16<<20 {
		t.Fatalf("the fixture reads %d bytes, too little to trip a lifetime budget", total)
	}

	responses := runServer(t, "/nonexistent.sock", lines...)

	if len(responses) != calls {
		t.Fatalf("responses = %d, want %d", len(responses), calls)
	}
	for i, resp := range responses {
		if resp["id"] != float64(i+1) {
			t.Fatalf("response %d has id %v, want %d", i, resp["id"], i+1)
		}
	}
}

// TestServeOversizedLineIsParseErrorAndKeepsServing verifies one line past the
// per-line bound is refused and dropped whole, and the next request is still
// answered.
func TestServeOversizedLineIsParseErrorAndKeepsServing(t *testing.T) {
	oversized := `{"jsonrpc":"2.0","id":1,"method":"tools/list","pad":"` +
		strings.Repeat("x", maxLineInput) + `"}`

	responses := runServer(t, "/nonexistent.sock",
		oversized,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)

	if len(responses) != 2 {
		t.Fatalf("responses = %d, want 2: %+v", len(responses), responses)
	}
	rpcErr, _ := responses[0]["error"].(map[string]any)
	if rpcErr["code"] != float64(codeParseError) {
		t.Errorf("error = %+v, want code %d", rpcErr, codeParseError)
	}
	if responses[1]["id"] != float64(2) {
		t.Errorf("server stopped serving after an oversized line: %+v", responses[1])
	}
}
