package journal

import "strings"

// SanitizeText makes one journal field safe both to paste into an agent's
// context and to render in the TUI. The journal is a trusted input channel —
// an entry lands verbatim in every sibling session's prompt and in the N
// overlay — so no field may forge a line, clear the screen, or move the cursor.
//
// The policy, applied rune by rune so multi-byte characters survive intact:
//
//   - CR, LF, VT, FF, NEL (U+0085), LS (U+2028) and PS (U+2029) become a
//     space. These are the line breaks; any one of them lets a field forge an
//     extra line in a block whose lines are the record.
//   - ESC, every other C0 control byte (0x00–0x1F) and DEL (0x7F) are dropped.
//     ESC introduces escape sequences — an erase-screen one corrupted the
//     overlay render — and the rest carry no meaning in a one-line field.
//   - Runs of spaces (converted or literal) collapse to one, and the result is
//     trimmed, so a field that was mostly line breaks does not render as a gap.
//
// This is the canonical sanitizer. The post handler applies it before storing,
// and both readers — the pull formatter and the overlay — apply it again,
// because journals written by older builds or edited by hand are still on disk.
func SanitizeText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	pendingSpace := false
	for _, r := range s {
		switch {
		case r == ' ' || isLineBreak(r):
			pendingSpace = true
		case r < 0x20 || r == 0x7f:
			// ESC and the rest of C0, plus DEL: dropped outright.
		default:
			// A leading space is never written and a trailing one is never
			// flushed, which is what trims the result.
			if pendingSpace && b.Len() > 0 {
				b.WriteRune(' ')
			}
			pendingSpace = false
			b.WriteRune(r)
		}
	}
	return b.String()
}

// isLineBreak reports whether r is one of the runes a renderer may treat as
// ending a line. It must be tested before the C0 range: VT and FF live in it.
func isLineBreak(r rune) bool {
	switch r {
	case '\n', '\r', '\v', '\f', '\u0085', '\u2028', '\u2029':
		return true
	}
	return false
}
