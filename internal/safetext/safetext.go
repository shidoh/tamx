// Package safetext makes text that came from a server or another person safe to
// print to a terminal or show to a model.
package safetext

import (
	"strings"
	"unicode"
)

const replacement = '�'

// Body keeps a multi-line text verbatim except for characters a terminal acts on:
// C0 controls other than \n and \t, DEL and C1 controls (U+0080-U+009F) become U+FFFD,
// so escape sequences (cursor moves, OSC 52 clipboard writes, hidden text) are inert.
// CRLF becomes LF; a lone CR (which lets a line overwrite itself) is replaced. Bidi
// embeddings, overrides and isolates (U+202A-U+202E, U+2066-U+2069) and the marks LRM, RLM
// and ALM (U+200E, U+200F, U+061C) are replaced too, so
// text cannot be shown in an order other than the one it is read in ("Trojan Source").
func Body(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) || isBidiControl(r) {
			return replacement
		}
		return r
	}, s)
}

func isBidiControl(r rune) bool {
	return (r >= '\u202a' && r <= '\u202e') || (r >= '\u2066' && r <= '\u2069') ||
		r == '\u200e' || r == '\u200f' || r == '\u061c'
}

// Line makes a single-line field safe: control, format, bidi and line-separator
// characters become spaces, runs of spaces collapse, and the result is capped at
// max runes (an ellipsis marks the cut). max <= 0 means no cap.
func Line(s string, max int) string {
	var b strings.Builder
	space := true
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.IsSpace(r) || r == ' ' || r == ' ' ||
			isBidiControl(r) {
			r = ' '
		}
		if r == ' ' {
			if space {
				continue
			}
			space = true
		} else {
			space = false
		}
		b.WriteRune(r)
	}
	out := strings.TrimRight(b.String(), " ")
	if rs := []rune(out); max > 0 && len(rs) > max {
		out = string(rs[:max]) + "…"
	}
	return out
}
