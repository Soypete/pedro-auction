package server

import (
	"strconv"
	"testing"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/voice"
)

func TestStealVoice(t *testing.T) {
	dir, urls := clips(t)
	ann := voice.NewAnnouncer(dir, lots, names)
	a := testAuction(t)
	a.cues = make(chan voice.Cue, 1)
	pool := &fakePool{ready: true}
	a.live = commentary{pool: pool, on: true, played: map[int]int{}}
	check := func(ev auction.Event, key string) {
		t.Helper()
		a.announce(ev, auction.PhaseReady)
		messages := ann.Messages(<-a.cues)
		if key == "" {
			if len(messages) != 0 {
				t.Fatal(messages)
			}
			return
		}
		if len(messages) != 1 || messages[0].URLs[0] != urls[key] {
			t.Fatal(key, messages)
		}
	}
	for i := 1; i <= 3; i++ {
		a.state.Steal = i
		a.state.Phase = auction.PhaseBidding
		a.updateBanter()
		if !pool.off {
			t.Fatal("banter active")
		}
		check(auction.Event{Type: auction.EvStart, Steal: i}, "steal_intro/"+strconv.Itoa(i))
		if i == 1 {
			check(auction.Event{Type: auction.EvBid, Player: "nora", Amount: 25}, "name/nora")
			check(auction.Event{Type: auction.EvGoingOnce}, "going_once/1")
			check(auction.Event{Type: auction.EvGoingTwice}, "going_twice/1")
			check(auction.Event{Type: auction.EvSold, Player: "nora"}, "sold/nora/1")
		}
		a.state.Steal = 0
		a.state.Phase = auction.PhaseReady
		a.updateBanter()
		if pool.off {
			t.Fatal("banter did not resume")
		}
		check(auction.Event{Type: auction.EvSteal, Lot: i}, "steal_done/"+strconv.Itoa(i))
	}
	check(auction.Event{Type: auction.EvUnsold}, "")
	check(auction.Event{Type: auction.EvUnsold, Lot: 1}, "unsold/1")
}
