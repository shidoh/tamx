package safetext

import (
	"strings"
	"testing"
)

func TestBodyNeutralisesTerminalEscapes(t *testing.T) {
	cases := map[string]string{
		"up\x1b[1Ahere":                "up�[1Ahere",
		"\x1b]52;c;ZWNobyBoaQ==\x07ok": "�]52;c;ZWNobyBoaQ==�ok",
		"\x1b[8mhidden\x1b[0m":         "�[8mhidden�[0m",
		"c1\u009b31m csi\u0085":        "c1�31m csi�",
		"del\x7f":                      "del�",
		"keep\n\ttabs and lines\r\nok": "keep\n\ttabs and lines\nok",
		"lone\rcr":                     "lone�cr",
		"unicode stays: café ſ → ✓":    "unicode stays: café ſ → ✓",
	}
	for in, want := range cases {
		if got := Body(in); got != want {
			t.Errorf("Body(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLine(t *testing.T) {
	if got := Line("sam\n[tamx] fake\x1b[2J  line", 100); got != "sam [tamx] fake [2J line" {
		t.Errorf("got %q", got)
	}
	if got := Line("‮evil⁦", 100); got != "evil" {
		t.Errorf("got %q", got)
	}
	long := strings.Repeat("x", 500)
	if got := Line(long, 300); len([]rune(got)) != 301 || !strings.HasSuffix(got, "…") {
		t.Errorf("cap failed: %d runes", len([]rune(got)))
	}
}
