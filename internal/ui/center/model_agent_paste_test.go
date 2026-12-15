package center

import (
	"strings"
	"testing"
)

// Breaks if text from GitLab can end the bracketed paste early or carry a CR
// or Enter: either would submit the prompt instead of leaving it for the user.
func TestShouldPasteWithoutAnyCarriageReturnOrEarlyPasteEnd(t *testing.T) {
	hostile := "line one\r\nline two\x1b[201~\rrm -rf /\r\x1b[31mred\x9b0m"

	payload := agentPastePayload(hostile)

	body, found := strings.CutPrefix(payload, bracketedPasteStart)
	body, closed := strings.CutSuffix(body, bracketedPasteEnd)
	if !found || !closed {
		t.Fatalf("payload %q is not one bracketed paste", payload)
	}
	if strings.ContainsAny(body, "\r\x1b\u009b") || strings.IndexByte(body, 0x9b) >= 0 {
		t.Fatalf("paste body %q still holds CR or an escape", body)
	}
	if strings.ContainsRune(payload[strings.LastIndex(payload, bracketedPasteEnd):], '\r') {
		t.Fatalf("payload %q sends a CR after the closing bracket", payload)
	}
	if expectedOutput := "line one\nline two[201~\nrm -rf /\n[31mred0m"; body != expectedOutput {
		t.Fatalf("body = %q, want %q", body, expectedOutput)
	}
}
