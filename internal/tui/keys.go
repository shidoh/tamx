package tui

import (
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

// russianKeys maps the letters of the Russian ЙЦУКЕН layout to the US keys in the same place,
// so command keys work whatever layout is on.
var russianKeys = map[rune]rune{
	'й': 'q', 'ц': 'w', 'у': 'e', 'к': 'r', 'е': 't', 'н': 'y', 'г': 'u', 'ш': 'i', 'щ': 'o', 'з': 'p',
	'х': '[', 'ъ': ']', 'ф': 'a', 'ы': 's', 'в': 'd', 'а': 'f', 'п': 'g', 'р': 'h', 'о': 'j', 'л': 'k',
	'д': 'l', 'ж': ';', 'э': '\'', 'я': 'z', 'ч': 'x', 'с': 'c', 'м': 'v', 'и': 'b', 'т': 'n', 'ь': 'm',
	'б': ',', 'ю': '.', 'ё': '`',
}

// keyOf is a key as the command keys name it. A letter of another layout becomes the US key in
// the same place: the one the terminal reports (BaseCode, with the kitty keyboard protocol),
// else the Russian layout's, also when pressed with ctrl. Shift keeps the letter upper case;
// other modifiers, named keys and letters with no US place are left as they are. The / key types
// a full stop in the Russian layout. Typed text (folder names, letters) is read from the key's
// Text, not from here, so it stays as written.
func keyOf(msg tea.KeyPressMsg) string {
	k := msg.String()
	if k == "." && (msg.BaseCode == 0 || msg.BaseCode == '/') {
		return "/" // the / key of the Russian layout; no command is on the full stop
	}
	if msg.Mod == tea.ModCtrl && msg.BaseCode == 0 {
		if base, ok := russianKeys[unicode.ToLower(msg.Code)]; ok {
			return "ctrl+" + string(base)
		}
	}
	r, size := utf8.DecodeRuneInString(msg.Text)
	if size == 0 || size != len(msg.Text) || r < utf8.RuneSelf || msg.Mod&^tea.ModShift != 0 {
		return k
	}
	base := msg.BaseCode
	if base == 0 || base >= utf8.RuneSelf {
		var ok bool
		if base, ok = russianKeys[unicode.ToLower(r)]; !ok {
			return k
		}
	}
	if unicode.IsUpper(r) {
		base = unicode.ToUpper(base)
	}
	return string(base)
}
