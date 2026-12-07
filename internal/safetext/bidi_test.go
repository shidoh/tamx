package safetext

import "testing"

// Regression: bidi overrides and isolates (Trojan Source) must not reorder a printed body.
func TestBodyReplacesBidiControls(t *testing.T) {
	for _, r := range []rune{0x202A, 0x202B, 0x202C, 0x202D, 0x202E, 0x2066, 0x2067, 0x2068, 0x2069} {
		if got := Body("a" + string(r) + "b"); got != "a�b" {
			t.Errorf("%U: got %q", r, got)
		}
	}
}

// Regression: the implicit marks LRM, RLM and ALM also reorder the neutral characters
// around them, so a printed body must not keep them either.
func TestBodyReplacesBidiMarks(t *testing.T) {
	for _, r := range []rune{0x200E, 0x200F, 0x061C} {
		if got := Body("a" + string(r) + "b"); got != "a�b" {
			t.Errorf("%U: got %q", r, got)
		}
	}
}

func TestLineReplacesBidiMarks(t *testing.T) {
	for _, r := range []rune{0x200E, 0x200F, 0x061C} {
		if got := Line("a"+string(r)+"b", 0); got != "a b" {
			t.Errorf("%U: got %q", r, got)
		}
	}
}
