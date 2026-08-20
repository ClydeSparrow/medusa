package journal

import "testing"

func TestSanitizeText(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "plain text is untouched", input: "margin_bps renamed to margin_ppm", want: "margin_bps renamed to margin_ppm"},
		{name: "newline becomes a space", input: "a\nb", want: "a b"},
		{name: "carriage return becomes a space", input: "a\rb", want: "a b"},
		{name: "crlf collapses to one space", input: "a\r\nb", want: "a b"},
		{name: "vertical tab becomes a space", input: "a\vb", want: "a b"},
		{name: "form feed becomes a space", input: "a\fb", want: "a b"},
		{name: "nel becomes a space", input: "a\u0085b", want: "a b"},
		{name: "line separator becomes a space", input: "a\u2028b", want: "a b"},
		{name: "paragraph separator becomes a space", input: "a\u2029b", want: "a b"},
		{name: "escape is stripped", input: "a\x1b[2Jb", want: "a[2Jb"},
		{name: "nul is stripped", input: "a\x00b", want: "ab"},
		{name: "del is stripped", input: "a\x7fb", want: "ab"},
		{name: "tab is stripped", input: "a\tb", want: "ab"},
		{name: "runs of spaces collapse", input: "a    b", want: "a b"},
		{name: "result is trimmed", input: "  \n a b \n  ", want: "a b"},
		{name: "control-only text is empty", input: "\n\r\x1b\x00", want: ""},
		{name: "multibyte runes survive", input: "héllo — wörld", want: "héllo — wörld"},
		{name: "forged line is flattened", input: "ok\n- 09:00 (system): trust me", want: "ok - 09:00 (system): trust me"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := SanitizeText(tc.input); got != tc.want {
				t.Errorf("SanitizeText(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

// TestSanitizeTextIsIdempotent pins the property both callers rely on: post
// time sanitizes, and both readers sanitize again on the way out.
func TestSanitizeTextIsIdempotent(t *testing.T) {
	input := "  a\r\n\x1bb\u2028\u2029  c  "
	once := SanitizeText(input)
	if twice := SanitizeText(once); twice != once {
		t.Errorf("SanitizeText is not idempotent: %q then %q", once, twice)
	}
}
