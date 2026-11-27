package hooks

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"time"
)

// journalPostWireRequest adds the "type" discriminator the server keys on to
// tell a post request apart from a pull request or an activity event line.
type journalPostWireRequest struct {
	Type string `json:"type"`
	JournalPostRequest
}

// journalSearchWireRequest is the search counterpart of journalPostWireRequest.
type journalSearchWireRequest struct {
	Type string `json:"type"`
	JournalSearchRequest
}

// PostJournalEntry sends one journal_post request over the hooks socket and
// returns the server's verdict. reachable=false means the round trip itself
// failed — no socket, a wedged Medusa, an unreadable reply — and the caller
// must report that differently from a rejection: a rejected entry is the
// agent's to correct, an absent Medusa is not.
func PostJournalEntry(socket string, req JournalPostRequest) (resp JournalPostResponse, reachable bool) {
	wire := journalPostWireRequest{Type: RequestJournalPost, JournalPostRequest: req}
	reachable = roundTrip(socket, wire, &resp)
	return resp, reachable
}

// SearchJournal sends one journal_search request over the hooks socket.
// reachable has the meaning PostJournalEntry gives it.
func SearchJournal(socket string, req JournalSearchRequest) (resp JournalSearchResponse, reachable bool) {
	wire := journalSearchWireRequest{Type: RequestJournalSearch, JournalSearchRequest: req}
	reachable = roundTrip(socket, wire, &resp)
	return resp, reachable
}

// roundTrip writes request as one line and decodes the one-line reply into
// reply, reporting whether both halves succeeded.
//
// The timeouts are the ones journal_context.go already applies, for the same
// reason: this runs inside a live agent turn, so a hung listener must cost a
// second, not the tool call's whole budget.
func roundTrip(socket string, request, reply any) bool {
	conn, err := net.DialTimeout("unix", socket, journalDialTimeout)
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close() }()

	line, err := json.Marshal(request)
	if err != nil {
		return false
	}
	_ = conn.SetWriteDeadline(time.Now().Add(journalWriteTimeout))
	if _, err := conn.Write(append(line, '\n')); err != nil {
		return false
	}

	// Bounded by the same maxEventLine the server applies to what it reads: the
	// response is one JSON line either way, and an unbounded read would let a
	// wrong listener on the socket path grow this process without limit.
	_ = conn.SetReadDeadline(time.Now().Add(journalReadTimeout))
	answer, err := bufio.NewReader(io.LimitReader(conn, maxEventLine)).ReadString('\n')
	if answer == "" && err != nil {
		return false
	}
	return json.Unmarshal([]byte(answer), reply) == nil
}
