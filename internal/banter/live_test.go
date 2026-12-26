package banter

import (
	"errors"
	"testing"
)

func TestLiveLinesMatchTheState(t *testing.T) {
	bid := Facts{Public: "Gummy Bear Mountain. A 3 pound pile of bears.", Secrets: []string{"Chocolate Coins"}, Players: []string{"Ben", "Ivy", "Nora", "Will"},
		Items: []string{"Gummy Bear Mountain", "Licorice Rope"},
		Names: []string{"Ben"}, Lot: 7, Amount: 45, Ask: 50, HasBid: true, MostWord: 14}
	sold := bid
	sold.Sold, sold.Ask = true, 0
	open := bid
	open.Names, open.Amount, open.Ask, open.HasBid, open.MostWord = nil, 0, 0, false, 30
	pot := open
	pot.Payout, pot.Amount = true, 10
	for _, c := range []struct {
		name string
		f    Facts
		line string
		want error
	}{
		{"leader and price", bid, "Ben is in at $45! Who has fifty?", nil},
		{"words", bid, "Forty-five dollars, wow! Who will go to 50?", nil},
		{"item words", bid, "Those Gummy Bears are waving at you!", nil},
		{"one is no number", bid, "Who wants this one?", nil},
		{"number in the item", bid, "Three pounds of bears, people!", nil},
		{"big is fine", bid, "Big cheer for the bears!", nil},
		{"wrong price", bid, "Ben is in at $55!", ErrNumber},
		{"wrong price in words", bid, "One hundred dollars, anyone?", ErrNumber},
		{"cents", bid, "Only $4.50!", ErrNumber},
		{"split number", bid, "Forty nine dollars!", ErrNumber},
		{"other player", bid, "Ivy, will you go higher?", ErrName},
		{"other player at the start", bid, "Nora leads!", ErrName},
		{"nobody we know", bid, "Come on, Alex, jump in!", ErrName},
		{"nobody we know at the start", bid, "Alex takes the lead!", ErrName},
		{"possessive", bid, "That is Ivy's favorite!", ErrName},
		{"a name that is a word", bid, "Who will jump in?", nil},
		{"small letters", bid, "ivy leads!", ErrName},
		{"small letters, later", bid, "Hooray, nora has it!", ErrName},
		{"capitals", bid, "IVY leads!", ErrName},
		{"half a name's case", bid, "iVy, higher!", ErrName},
		{"without the apostrophe", bid, "That is ivys favorite!", ErrName},
		{"a stranger in small letters", bid, "wow, alex leads!", ErrName},
		{"will as a name", bid, "Look, will leads!", ErrName},
		{"next price as his bid", bid, "Ben bids $50!", ErrNumber},
		{"next price in words", bid, "Ben is in at fifty dollars!", ErrNumber},
		{"next price as the bid", bid, "The bid is fifty!", ErrNumber},
		{"next price alone", bid, "Fifty dollars!", ErrNumber},
		{"next price, said to be next", bid, "Next bid is fifty dollars!", nil},
		{"asks for the next price", bid, "Do I hear fifty?", nil},
		{"asks for what is bid already", bid, "Who will give me 45?", ErrNumber},
		{"beat it", bid, "Who can beat 45?", nil},
		{"beat the wrong one", bid, "Who can beat fifty?", ErrNumber},
		{"item number as money", open, "Bids open at seven dollars!", ErrNumber},
		{"another item's number", open, "Here is item eight!", ErrNumber},
		{"item one", open, "Here is item one!", ErrNumber},
		{"another item", bid, "Who wants the licorice rope?", ErrName},
		{"outbid", bid, "Ben is out!", ErrClaim},
		{"sale", bid, "Sold to Ben!", ErrClaim},
		{"winner", bid, "Ben wins!", ErrClaim},
		{"clock", bid, "Going once!", ErrClaim},
		{"last call", bid, "Last call, friends!", ErrClaim},
		{"no bids", bid, "No bids yet, friends!", ErrClaim},
		{"no bids is true", open, "Nobody? The bears are lonely!", nil},
		{"secret", bid, "I smell chocolate!", ErrSecret},
		{"secret plural", bid, "A coin for your thoughts!", ErrSecret},
		{"gift", bid, "Grab a free bear!", ErrNumber},
		{"money talk", bid, "Ben has money to burn!", ErrUnkind},
		{"poor", bid, "Ben is broke!", ErrUnkind},
		{"age", bid, "What a clever old bidder!", ErrUnkind},
		{"insult", bid, "Do not be stupid!", ErrUnkind},
		{"size and name", bid, "Look at little Ben go!", ErrUnkind},
		{"gender", bid, "Give her a cheer!", ErrUnkind},
		{"long", bid, "Bears bears bears bears bears bears bears bears bears bears bears bears bears bears bears!", ErrLong},
		{"script", bid, "Бен!", ErrUnreadable},
		{"nothing", bid, "!!!", ErrUnreadable},
		{"real sale", sold, "Hooray, Ben wins the bears for $45!", nil},
		{"wrong winner", sold, "Hooray, Nora wins the bears!", ErrName},
		{"wrong winner in small letters", sold, "Hooray, ivy wins!", ErrName},
		{"wrong receiver", sold, "The bears go home to ivy!", ErrName},
		{"stranger wins", sold, "hooray, alex wins the bears!", ErrName},
		{"item goes to nobody we know", sold, "It goes to alex!", ErrName},
		{"wrong price paid", sold, "Ben wins the bears for $50!", ErrNumber},
		{"intro", open, "Item number seven, friends! It is Gummy Bear Mountain, a sugary summit!", nil},
		{"intro with a price", open, "Bids open at twenty dollars!", ErrNumber},
		{"payout", pot, "The pot pays ten dollars to everyone!", nil},
		{"every single", pot, "Ten dollars to every single player!", nil},
		{"single people", pot, "Ten dollars for the single ones!", ErrUnkind},
		{"wrong payout", pot, "The pot pays twenty dollars to everyone!", ErrNumber},
	} {
		if got := c.f.Check(Tidy(c.line)); !errors.Is(got, c.want) || (got == nil) != (c.want == nil) {
			t.Errorf("%s: %q: got %v, want %v", c.name, c.line, got, c.want)
		}
	}
}

func TestTidy(t *testing.T) {
	for in, want := range map[string]string{
		"**Wow** 🍬 — look at “that”!": "Wow, look at that!",
		"It’s  candy…\nnow":           "It's candy... now",
	} {
		if got := Tidy(in); got != want {
			t.Errorf("Tidy(%q) = %q, want %q", in, got, want)
		}
	}
}
