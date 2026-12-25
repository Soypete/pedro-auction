package listen

import "testing"

func TestStartCommands(t *testing.T) {
	for _, prefix := range []string{"", "Okay ", "okay, "} {
		for _, s := range []string{"Start!", "start item", "start the item", "start item 22", "start item twenty two", "start item twenty-two", "Start the auction.", "start bidding", "next", "next item"} {
			if ok, _ := Start(prefix+s, 22, false); !ok {
				t.Error(prefix + s)
			}
			if ok, _ := Start(prefix+s, 22, true); ok {
				t.Error("opened steal", prefix+s)
			}
		}
		for _, s := range []string{"start steal", "start steel", "star steal", "star steel"} {
			for _, offered := range []bool{true, false} {
				if ok, hint := Start(prefix+s, 22, offered); ok != offered || hint {
					t.Errorf("%q offered=%t got start=%t hint=%t", prefix+s, offered, ok, hint)
				}
			}
		}
	}
	for _, s := range []string{"lets start eating", "who is next", "Pedro start", "auctioneer start", "start item 23", "Ben", "sold", "undo", "payout", "settle", "transfer", "start steal", "okay okay start", "star item", "stop bidding", "start now", "start the item two"} {
		if ok, _ := Start(s, 22, false); ok {
			t.Error("unexpected command", s)
		}
	}
	for _, s := range []string{"start", "next"} {
		if ok, hint := Start(s, 1, true); ok || !hint {
			t.Error(s)
		}
	}
}
