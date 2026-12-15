package hooks

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"
)

// SocketName is the Unix socket filename inside the hooks directory. Hook
// commands write one JSON event line per connection; the socket's existence
// doubles as the "Medusa is running" signal, so hooks are a silent no-op
// while Medusa is stopped (unlike event files, which would accumulate).
const SocketName = "medusa.sock"

// SocketPath returns the hooks socket path for a hooks directory.
func SocketPath(hooksDir string) string {
	return filepath.Join(hooksDir, SocketName)
}

// maxEventLine bounds a single event message so a misbehaving writer cannot
// hold a read goroutine on unbounded input.
const maxEventLine = 64 * 1024

// connReadTimeout bounds how long a connection may take to deliver its line.
const connReadTimeout = 5 * time.Second

// Server listens on a Unix socket for JSON lines written by Claude Code
// hooks. Protocol: one JSON object per connection, newline-terminated; the
// server closes the connection after handling the line, which also signals nc
// to exit. Four shapes share the socket, told apart by the "type" field:
// an activity event (no "type") is dispatched to the onEvent callback, and a
// "journal_pull" (journal_pull.go), "journal_post" (journal_post.go) or
// "journal_search" (journal_search.go) request is answered with one response
// line on the same connection.
type Server struct {
	listener net.Listener
	onEvent  func(HookEvent)
	// journalPuller answers journal_pull requests (journal_pull.go); nil until
	// SetJournalPuller is called, which must happen before Run.
	journalPuller func(JournalPullRequest) string
	// journalPoster answers journal_post requests (journal_post.go); nil until
	// SetJournalPoster is called, which must happen before Run.
	journalPoster func(JournalPostRequest) JournalPostResponse
	// journalSearcher answers journal_search requests (journal_search.go); nil
	// until SetJournalSearcher is called, which must happen before Run.
	journalSearcher func(JournalSearchRequest) JournalSearchResponse
}

// NewServer creates the hooks socket listener. A leftover socket file from an
// unclean shutdown is removed; a socket with a live listener means another
// Medusa instance is running, which is an error (the caller falls back to
// the file watcher only).
func NewServer(socketPath string, onEvent func(HookEvent)) (*Server, error) {
	if _, err := os.Stat(socketPath); err == nil {
		conn, err := net.DialTimeout("unix", socketPath, time.Second)
		if err == nil {
			_ = conn.Close()
			return nil, fmt.Errorf("hooks socket %s is held by another instance", socketPath)
		}
		_ = os.Remove(socketPath)
	}
	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, err
	}
	return &Server{listener: ln, onEvent: onEvent}, nil
}

// Run accepts connections until the context is canceled.
func (s *Server) Run(ctx context.Context) error {
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = s.listener.Close()
		case <-done:
		}
	}()
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		go s.handleConn(conn)
	}
}

func (s *Server) handleConn(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetReadDeadline(time.Now().Add(connReadTimeout))
	line, err := bufio.NewReader(io.LimitReader(conn, maxEventLine)).ReadString('\n')
	// A writer that closes without a trailing newline still delivers a line
	// with err == io.EOF; only give up when nothing was read.
	if line == "" && err != nil {
		return
	}
	if s.dispatchRequest(conn, []byte(line)) {
		return
	}
	s.handleEventLine([]byte(line))
}

// dispatchRequest answers a journal request and reports whether line was one.
// It reads only the type, and runs before the event decode: a journal line
// carries no event, and its fields (a malformed cwd, say) must reach the
// journal handler, which answers with a refusal, rather than fail the event
// struct's decode and leave the caller waiting on no reply.
func (s *Server) dispatchRequest(conn net.Conn, line []byte) bool {
	var head struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(line, &head) != nil {
		return false
	}
	switch head.Type {
	case RequestJournalPull:
		s.handleJournalPull(conn, line)
	case RequestJournalPost:
		s.handleJournalPost(conn, line)
	case RequestJournalSearch:
		s.handleJournalSearch(conn, line)
	default:
		return false
	}
	return true
}

// handleEventLine decodes one lifecycle event line and hands it to onEvent.
func (s *Server) handleEventLine(line []byte) {
	var raw struct {
		Event           string `json:"event"`
		TS              int64  `json:"ts"`
		Session         string `json:"session"`
		Message         string `json:"message"`
		Tool            string `json:"tool"`
		Outstanding     *int   `json:"outstanding"`
		ClaudeSessionID string `json:"claude_session_id"`
		AgentType       string `json:"agent_type"`
		Cwd             string `json:"cwd"`
		Workspace       string `json:"workspace"`
	}
	if err := json.Unmarshal(line, &raw); err != nil {
		return
	}
	if raw.Event == "" || (raw.Session == "" && !IsControlEvent(EventType(raw.Event))) {
		return
	}
	outstanding := OutstandingUnknown
	if raw.Outstanding != nil && *raw.Outstanding >= 0 {
		outstanding = *raw.Outstanding
	}
	if s.onEvent == nil {
		return
	}
	s.onEvent(HookEvent{
		SessionName:     raw.Session,
		Event:           EventType(raw.Event),
		Timestamp:       parseHookTS(raw.TS),
		Message:         raw.Message,
		Tool:            raw.Tool,
		Outstanding:     outstanding,
		ClaudeSessionID: raw.ClaudeSessionID,
		AgentType:       raw.AgentType,
		Cwd:             raw.Cwd,
		WorkspaceID:     raw.Workspace,
	})
}

// Close stops the listener; the net package removes the socket file.
func (s *Server) Close() error {
	return s.listener.Close()
}
