package banter

import (
	"strings"
	"testing"
)

func TestCheck(t *testing.T) {
	for _, line := range []string{
		"", "!!!", strings.Repeat("a", 121), strings.Repeat("hey ", 19),
		"hey\nhey", "sweet 🍬", "hello;", "cash $", "hi 3", "twenty-five", "dóllar",
		"Going ONCE", "going twice", "S.O.L.D!", "last-call", "wínner", "bid is", "N-o.rá", "No\u0301ra",
		"old", "young", "baby", "fat", "broke", "poor", "rich", "cheap", "loser", "nothing", "empty handed", "wallet", "stupid", "beer", "naked", "s.h.i.t",
		"Peá-nut", "caramel", "pеanut",
	} {
		if Check(line, []string{"a bag of Peanut Caramel"}, []string{"Nora"}) == nil {
			t.Errorf("accepted %q", line)
		}
	}
	for _, line := range []string{"Look at that candy fly!", "It's a sprinkle parade!", "Café confetti!", strings.Repeat("a", 120), strings.Repeat("hey ", 18)} {
		if err := Check(line, []string{"A bag of Peanut Caramel"}, []string{"Nora"}); err != nil {
			t.Errorf("rejected %q", line)
		}
	}
}

func TestPublicException(t *testing.T) {
	s := PublicState{LotName: "Caramel adventure", Clue: "Péanut surprise"}
	private := privateWords(s, []string{"peanut caramel fudge"})
	if Check("Peanut caramel!", private, nil) != nil || Check("Fudge!", private, nil) == nil {
		t.Fatal(private)
	}
}
