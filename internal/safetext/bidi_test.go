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
