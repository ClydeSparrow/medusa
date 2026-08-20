package hooks

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"time"
)

// journalContextPayload is the subset of a Claude Code SessionStart or
// UserPromptSubmit hook payload journal-context needs. Both event kinds
// carry session_id and cwd; hook_event_name decides the pull mode.
type journalContextPayload struct {
	SessionID     string `json:"session_id"`
	Cwd           string `json:"cwd"`
	HookEventName string `json:"hook_event_name"`
}

// These bound the round trip to the hooks socket so a hung or absent Medusa
// can never stall a Claude Code prompt. The server's own work is tens of
// milliseconds, so a second is already generous slack; the budget matters
// because UserPromptSubmit runs this on every prompt in every session on the
// profile, and a wedged Medusa would otherwise charge each one the full wait.
// Package-level vars so tests can shorten them (precedent: lookPath in
// internal/ide).
var (
	journalDialTimeout  = time.Second
	journalWriteTimeout = time.Second
	journalReadTimeout  = time.Second
)

// ParseJournalContextPayload extracts a journal-pull request from a
// SessionStart or UserPromptSubmit hook payload. ok is false when the
// payload lacks a session id or event name, in which case there is nothing
// to ask for.
func ParseJournalContextPayload(stdin []byte) (req JournalPullRequest, hookEventName string, ok bool) {
	var p journalContextPayload
	if err := json.Unmarshal(stdin, &p); err != nil || p.SessionID == "" || p.HookEventName == "" {
		return JournalPullRequest{}, "", false
	}
	mode := JournalModeDelta
	if p.HookEventName == "SessionStart" {
		mode = JournalModeStart
	}
	return JournalPullRequest{SessionID: p.SessionID, Cwd: p.Cwd, Mode: mode}, p.HookEventName, true
}

// journalPullWireRequest adds the "type" discriminator the server keys on to
// tell a pull request apart from an activity event line (event.go).
type journalPullWireRequest struct {
	Type string `json:"type"`
	JournalPullRequest
}

// PullJournalContext sends one journal_pull request over the hooks socket
// and returns the context string from the response. Any failure — no
// socket, a hung server, a malformed response — reports ok=false rather than
// an error: the caller's only correct reaction is silence.
func PullJournalContext(socket string, req JournalPullRequest) (context string, ok bool) {
	conn, err := net.DialTimeout("unix", socket, journalDialTimeout)
	if err != nil {
		return "", false
	}
	defer func() { _ = conn.Close() }()

	line, err := json.Marshal(journalPullWireRequest{Type: RequestJournalPull, JournalPullRequest: req})
	if err != nil {
		return "", false
	}
	_ = conn.SetWriteDeadline(time.Now().Add(journalWriteTimeout))
	if _, err := conn.Write(append(line, '\n')); err != nil {
		return "", false
	}

	// Bounded by the same maxEventLine the server applies to what it reads:
	// the response is one JSON line either way, and an unbounded read would
	// let a wrong listener on the socket path grow this process without limit.
	_ = conn.SetReadDeadline(time.Now().Add(journalReadTimeout))
	reply, err := bufio.NewReader(io.LimitReader(conn, maxEventLine)).ReadString('\n')
	if reply == "" && err != nil {
		return "", false
	}
	var resp struct {
		Context string `json:"context"`
	}
	if err := json.Unmarshal([]byte(reply), &resp); err != nil {
		return "", false
	}
	return resp.Context, true
}

// journalContextOutput is the JSON object journal-context prints to stdout
// when it has additional context to inject. hookEventName echoes the
// triggering event's name — Claude Code validates the two match.
type journalContextOutput struct {
	HookSpecificOutput struct {
		HookEventName     string `json:"hookEventName"`
		AdditionalContext string `json:"additionalContext"`
	} `json:"hookSpecificOutput"`
}

// BuildJournalContextOutput reads a SessionStart/UserPromptSubmit hook
// payload, pulls journal context for it over the hooks socket, and returns
// the bytes to print to stdout — or nil when there is nothing to inject
// (malformed payload, Medusa not running, timeout, or an empty delta). Nil
// is deliberately silent: this runs on every user prompt, so any failure
// must degrade to a no-op rather than surface inside the session.
func BuildJournalContextOutput(stdin []byte, socket string) []byte {
	req, hookEventName, ok := ParseJournalContextPayload(stdin)
	if !ok {
		return nil
	}
	context, ok := PullJournalContext(socket, req)
	if !ok || context == "" {
		return nil
	}
	var out journalContextOutput
	out.HookSpecificOutput.HookEventName = hookEventName
	out.HookSpecificOutput.AdditionalContext = context
	buf, err := json.Marshal(out)
	if err != nil {
		return nil
	}
	return append(buf, '\n')
}
