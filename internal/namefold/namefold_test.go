package namefold

import "testing"

func TestKeyEquatesAliases(t *testing.T) {
	cases := []struct{ a, b string }{
		{"secrets", "ſecrets"},    // long s
		{".ssh", ".ſsh"},          // long s in a dotfile
		{"config", "conﬁg"},       // fi ligature
		{"café.txt", "café.txt"}, // NFC vs NFD
		{"SECRETS", "secrets"},
		{"Straße", "STRASSE"},
	}
	for _, c := range cases {
		if Key(c.a) != Key(c.b) {
			t.Errorf("Key(%q)=%q != Key(%q)=%q", c.a, Key(c.a), c.b, Key(c.b))
		}
		if !Equal(c.a, c.b) {
			t.Errorf("Equal(%q, %q) = false", c.a, c.b)
		}
	}
}

func TestKeyKeepsDistinctNames(t *testing.T) {
	for _, c := range [][2]string{{"report.md", "report.txt"}, {"a", "b"}, {"data-s.txt", "data-t.txt"}} {
		if Equal(c[0], c[1]) {
			t.Errorf("Equal(%q, %q) = true", c[0], c[1])
		}
	}
}
