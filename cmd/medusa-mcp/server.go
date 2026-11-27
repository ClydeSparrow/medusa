package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// defaultProtocolVersion is what the handshake answers with when the client
// names none. It is a floor, not a pin: initialize echoes whatever version the
// client asked for, since this server implements only the three methods every
// revision of MCP shares, and disagreeing about the label would fail a
// handshake the two sides can otherwise complete.
const defaultProtocolVersion = "2025-06-18"

// serverVersion is reported in serverInfo. It tracks this bridge's protocol
// surface, not the Medusa release it shipped with.
const serverVersion = "1.0.0"

// serverInstructions is returned in the handshake. Claude Code puts server
// instructions in every session's system prompt, while tool descriptions are
// often deferred until the agent loads them, so this is the one place an agent
// is reliably told when to reach for either tool.
const serverInstructions = "This server is the Medusa group journal, shared by the sibling workspaces in your group. " +
	"Use post to record a decision, a contract change or a heads-up other workspaces must know. " +
	"Use search before settling a decision a sibling may already have made, or to look up a contract or decision by ticket, symbol or path."

// maxLineInput bounds one request line, and readerBufferSize is how much of it
// is held at a time. The bound is per line and not cumulative on purpose: a
// lifetime budget is spent by a long, entirely legitimate session and then
// silently ends the loop, costing the agent its journal tool for the rest of
// it. Per line, a client that never stops writing still cannot grow this
// process, and every well-formed request is answered however many came before.
const (
	maxLineInput     = 1 << 20
	readerBufferSize = 64 << 10
)

// The JSON-RPC 2.0 error codes this server emits. A tool that refuses its
// arguments is not one of these — see toolResult.
const (
	codeParseError     = -32700
	codeMethodNotFound = -32601
)

// rpcRequest is the half of an incoming line this server acts on. An absent id
// is what makes a line a notification, so ID must stay a RawMessage: json.Number
// or string would erase the difference between "no id" and "id 0" / "id """.
type rpcRequest struct {
	Method string          `json:"method"`
	ID     json.RawMessage `json:"id"`
	Params json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// serve runs the stdio loop until in reaches EOF, at which point the client has
// gone and the process is done. Every failure short of that is answered in
// protocol rather than by exiting: the client cannot restart the server
// mid-session, so a crash costs the agent its journal tool for the rest of it.
func serve(in io.Reader, out io.Writer, socket string) {
	reader := bufio.NewReaderSize(in, readerBufferSize)
	for {
		line, oversized, err := readLine(reader)
		switch {
		case oversized:
			writeResponse(out, errorResponse(nil, codeParseError, "request line too large"))
		case len(line) > 0:
			if resp := handleLine(line, socket); resp != nil {
				writeResponse(out, resp)
			}
		}
		if err != nil {
			return
		}
	}
}

// readLine returns the next newline-terminated line. A line longer than
// maxLineInput is drained to its newline and reported as oversized rather than
// buffered or half-parsed, so the session continues with the next request.
func readLine(r *bufio.Reader) (line []byte, oversized bool, err error) {
	for {
		chunk, err := r.ReadSlice('\n')
		// ReadSlice returns a view into the reader's buffer, invalidated by the
		// next read, so the append below is also the copy.
		if !oversized {
			line = append(line, chunk...)
			if len(line) > maxLineInput {
				oversized, line = true, nil
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return line, oversized, err
	}
}

// handleLine turns one input line into the response to write, or nil when there
// is nothing to answer. A notification — notifications/initialized and its
// kind — is told apart by its absent id and must not be answered at all; a line
// that failed to parse is answered with a null id, since the id it may have
// carried is exactly what could not be read.
func handleLine(line []byte, socket string) *rpcResponse {
	if len(bytes.TrimSpace(line)) == 0 {
		return nil
	}
	var req rpcRequest
	if err := json.Unmarshal(line, &req); err != nil {
		return errorResponse(nil, codeParseError, "parse error")
	}
	if len(req.ID) == 0 {
		return nil
	}
	switch req.Method {
	case "initialize":
		return result(req.ID, initializeResult(req.Params))
	case "tools/list":
		return result(req.ID, toolsListResult())
	case "tools/call":
		return result(req.ID, callTool(req.Params, socket))
	default:
		return errorResponse(req.ID, codeMethodNotFound, "unknown method: "+req.Method)
	}
}

func result(id json.RawMessage, payload any) *rpcResponse {
	return &rpcResponse{JSONRPC: "2.0", ID: id, Result: payload}
}

// errorResponse builds a protocol-level failure. A nil id marshals to null,
// which is what the spec requires when the request's id is unknowable.
func errorResponse(id json.RawMessage, code int, message string) *rpcResponse {
	return &rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: message}}
}

// initializeResult answers the handshake. The echoed protocol version is the
// client's own, so a newer client is not told to downgrade over a label this
// server does not act on.
func initializeResult(params json.RawMessage) map[string]any {
	version := defaultProtocolVersion
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if err := json.Unmarshal(params, &p); err == nil && p.ProtocolVersion != "" {
		version = p.ProtocolVersion
	}
	return map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{}},
		"serverInfo":      map[string]any{"name": "medusa", "version": serverVersion},
		"instructions":    serverInstructions,
	}
}

// writeResponse writes one response as a single line. Writes to os.Stdout are
// unbuffered syscalls, so the newline is the whole flush; a marshal failure is
// dropped rather than reported, because the only channel to report it on is the
// one that just failed to encode.
func writeResponse(out io.Writer, resp *rpcResponse) {
	buf, err := json.Marshal(resp)
	if err != nil {
		return
	}
	_, _ = out.Write(append(buf, '\n'))
}
