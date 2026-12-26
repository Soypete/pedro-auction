package banter

import "testing"

func TestAnswersMatchTheState(t *testing.T) {
	l := Ledger{Players: []string{"Ben", "Ivy", "Nora", "Will"}, Items: []string{"Gummy Bear Mountain", "Licorice Rope", "Mystery Bag No. 2", "Cotton Clouds"},
		Lot: 4, Item: "Cotton Clouds", Leader: "Ben", Bid: 40, Ask: 45, Pot: 80, Payout: 10,
		Sales: []Sale{{1, "Gummy Bear Mountain", "Ivy", 35}, {2, "Licorice Rope", "Nora", 20}, {3, "Mystery Bag No. 2", "Ivy", 25}}}
	for line, want := range map[string]bool{
		"Ben leads with $40.":            true,
		"Ben is ahead at forty dollars!": true,
		"ivy leads with $80":             false, // the review's case
		"Ivy leads with $40.":            false,
		"Ben leads with $45.":            false,
		"Ben bids $45.":                  false,
		"Somebody leads.":                false,
		"Ivy won item one, Gummy Bear Mountain, for thirty-five dollars.": true,
		"ivy won the licorice rope.":                                      false,
		"Nora won item one.":                                              false,
		"Ivy won item one for $20.":                                       false,
		"Ivy won Mystery Bag No. 2 for $25.":                              true,
		"Ivy got the Gummy Bear Mountain!":                                true,
		"Will won the Licorice Rope.":                                     false,
		"Ben did not win yet.":                                            false,
		"Ivy and Nora won it.":                                            false,
		"The pot is $80.":                                                 true,
		"The pot is $40.":                                                 false,
		"The pot is $80. Nora leads.":                                     false,
		"Everybody gets $10.":                                             false, // "gets" is about a prize
		"The payout is $10 for everyone.":                                 true,
		"The next bid is $45.":                                            true,
		"The next bid is $40.":                                            false,
		"This is item four, Cotton Clouds.":                               true,
		"This is item five.":                                              false,
		"Somebody won.":                                                   false,
		"The clock is paused.":                                            false,
		"That is a surprise!":                                             true,
		"Who bids how much?":                                              true, "Did you mean Nora?": true, "Nora leads, right?": false, "Who has $80?": false,
		"Three people have prizes.": false,
	} {
		if got := l.Check(line) == nil; got != want {
			t.Errorf("%q: %v, want %v", line, got, want)
		}
	}
}
