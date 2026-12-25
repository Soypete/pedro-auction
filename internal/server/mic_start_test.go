package server

import (
	"github.com/Soypete/pedro-auction/internal/auction"
	"testing"
)

func TestSpokenStart(t *testing.T) {
	g := newVoiceGame(t)
	for _, text := range []string{"Ben", "Pedro start", "auctioneer next", "lets start eating", "who is next", "start item 2", "sold", "undo", "payout", "transfer", "settle"} {
		g.say(text)
	}
	if g.state.Seq != 1 || g.mic.id != 0 {
		t.Fatal("unexpected action")
	}
	g.say("Okay, start item one.")
	if g.state.CurrentLot != 1 || !g.history[1].Voice {
		t.Fatal("wrong item")
	}
	g.say("Pedro Ben")
	g.leader("", 0)
	g.say("Ben")
	g.act("sold", 0)
	g.clock.Add(2999)
	if g.begin() != "" {
		t.Fatal("early restart")
	}
	g.clock.Add(1)
	g.say("next")
	if g.state.CurrentLot != 2 {
		t.Fatal("next item")
	}
}
func TestStartGuard(t *testing.T) {
	g := newVoiceGame(t, 1)
	g.act("toggle_voice_bids", 0)
	if g.begin() != "" {
		t.Fatal("manual mode")
	}
	g.act("toggle_voice_bids", 0)
	g.say("start")
	g.say("Gus")
	g.act("sold", 0)
	g.clock.Add(3000)
	g.say("next")
	g.say("start")
	if g.state.Steal != 0 {
		t.Fatal("implicit steal")
	}
	g.say("start steal")
	if g.state.Steal != 1 {
		t.Fatal("explicit steal")
	}
	for _, phase := range []string{auction.PhasePayout, auction.PhaseMakingChange, auction.PhaseSettling, auction.PhaseStealPick, auction.PhaseGift, auction.PhaseTrade} {
		g.state.Phase = phase
		if g.begin() != "" {
			t.Fatal(phase)
		}
	}
	g.state.Phase = auction.PhaseReady
	g.state.Payout = &auction.Payout{}
	if g.begin() != "" {
		t.Fatal("pending payout")
	}
}
