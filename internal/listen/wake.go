package listen

import (
	"strings"
	"unicode"
)

// wakeWords are "Pedro" and the nearest things speech-to-text could write for it.
// Measured over ten computer voices it writes "Pedro" or something far away, such
// as "row". Peter, Petra and pretty are real words at a party and stay out.
var wakeWords = map[string]bool{"pedro": true, "petro": true, "pedra": true, "pedrow": true, "paedro": true}

var beforeWake = map[string]bool{"hey": true, "hi": true, "ok": true, "okay": true}

// Wake says whether a phrase is addressed to Pedro: it starts with the name, or
// with "hey" and the name. alone means that nothing came after it. Talk about
// Pedro does not count.
func Wake(text string) (alone, ok bool) {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(words) > 1 && beforeWake[words[0]] {
		words = words[1:]
	}
	if len(words) == 0 || !wakeWords[words[0]] {
		return false, false
	}
	return len(words) == 1, true
}
