package listen

import (
	"strconv"
	"strings"
)

func phrase(text string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	return strings.Join(strings.Fields(strings.Trim(text, ".,!? ")), " ")
}

// Pedro belongs to the separate background agent, even if a name follows.
func Pedro(text string) bool {
	_, ok := Wake(text)
	return ok
}

// Start accepts whole utterances only. A numbered command must match the
// upcoming lot. A steal requires explicit confirmation.
func Start(text string, lot int, steal bool) (start, hint bool) {
	s := phrase(text)
	if strings.HasPrefix(s, "okay, ") {
		s = strings.TrimPrefix(s, "okay, ")
	} else {
		s = strings.TrimPrefix(s, "okay ")
	}
	if steal {
		switch s {
		case "start steal", "start steel", "star steal", "star steel":
			return true, false
		}
		return false, s == "start" || s == "next"
	}
	switch s {
	case "start", "start item", "start the item", "start the auction", "start bidding", "next", "next item":
		return true, false
	}
	if lot < 1 || lot > 29 {
		return false, false
	}
	numbers := strings.Fields("zero one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty")
	word := numbers[lot%10]
	if lot <= 20 {
		word = numbers[lot]
	} else {
		word = "twenty " + word
	}
	return s == "start item "+strconv.Itoa(lot) || s == "start item "+word || s == "start item "+strings.ReplaceAll(word, " ", "-"), false
}
