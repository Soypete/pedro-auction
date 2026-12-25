package listen

import (
	"slices"
	"testing"

	"github.com/Soypete/pedro-auction/internal/auctiontest"
)

func TestSpoken(t *testing.T) {
	r := roster(t, auctiontest.Players(t))
	for _, c := range []struct {
		text    string
		players []string
		dollars []int
	}{
		{"Ben bids forty-five.", []string{"ben"}, []int{45}},
		{"put Norah down for $55", []string{"nora"}, []int{55}},
		{"Ivy's bid is one hundred and twenty five dollars", []string{"ivy"}, []int{125}},
		{"Beatrice 40, then Ofelia 45", []string{"beatrix", "ophelia"}, []int{40, 45}},
		{"who won item four?", nil, []int{4}},
		{"", nil, nil},
	} {
		players, dollars := r.Spoken(c.text)
		if !slices.Equal(players, c.players) || !slices.Equal(dollars, c.dollars) {
			t.Errorf("%q: %v %v, want %v %v", c.text, players, dollars, c.players, c.dollars)
		}
	}
}
