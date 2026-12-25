package auction

import (
	"slices"
	"testing"
)

func stealGame(t *testing.T, counts ...int) *game {
	t.Helper()
	g := &game{t: t, s: NewState(), now: 1000000}
	g.apply(Event{Seq: 1, TimeMS: g.now, Type: EvInit, Players: sampleGuests(t), Prizes: testPrizes(), Steals: counts})
	return g
}

func pick(lot int) Command { return Command{Action: ActSteal, Lot: lot} }

func TestStealChipAndUndo(t *testing.T) {
	g := stealGame(t, 1)
	g.sell("ivy", 20)
	beforeStart := g.s
	g.act(ActStart)
	g.want("steal start", g.log[len(g.log)-1].Steal, 1)
	g.want("no lot", g.s.CurrentLot, 0)
	g.want("queue", g.s.Queue, beforeStart.Queue)
	g.refused(CodeBidTooLow, bidCmd("ben", 15))
	g.refused(CodeOverBalance, bidCmd("ben", 120))
	beforeBid := g.s
	g.over("ben", 120)
	beforeSold := g.s
	g.act(ActSold)
	g.phase(PhaseSettling)
	g.refused(CodeNotEnoughCash, Command{Action: ActSettle})
	g.refused(CodeWrongPhase, pick(1))
	beforeChip := g.s
	g.chip("gus", "ben", 20)
	beforeSettle := g.s
	g.act(ActSettle)
	g.phase(PhaseStealPick)
	g.has("ivy", 80)
	g.has("ben", 120)
	beforePick := g.s
	g.act(ActSkip)
	g.phase(PhaseReady)
	g.has("gus", 80)
	g.has("ben", 120)
	g.has("ivy", 80)
	g.want("skip consumed", HostView(g.s, g.now).StealNext, false)
	g.undoRestores(beforePick)
	g.do(pick(1))
	g.has("ivy", 200)
	g.has("ben", 0)
	g.want("pot", g.s.Pot, 20)
	g.replays()
	g.undoRestores(beforePick)
	g.undoRestores(beforeSettle)
	g.undoRestores(beforeChip)
	g.undoRestores(beforeSold)
	g.undoRestores(beforeBid)
	g.undoRestores(beforeStart)
	g.want("steal due again", HostView(g.s, g.now).StealNext, true)
	g.replays()
}

func TestStealDroppedAndNoChoices(t *testing.T) {
	g := stealGame(t, 1)
	g.sell("ivy", 20)
	g.act(ActStart)
	live := g.s
	g.wait(30000)
	g.phase(PhaseReady)
	g.want("steal dropped", HostView(g.s, g.now).StealNext, false)
	g.want("next", g.s.Queue[0], 2)
	g.want("no regular no-bid entry", len(g.s.NoBid), 0)
	g.undoRestores(live)
	g.act(ActResume)
	g.bid("ivy", 20)
	g.wait(34000)
	g.phase(PhaseStealPick)
	g.want("only skip", HostView(g.s, g.now).Stealable, []StealOption{})
	g.refused(CodeNotStealable, pick(1))
	g.act(ActSkip)
	g.has("ivy", 80)
	g.act(ActStart)
	g.want("regular lot", g.s.CurrentLot, 2)
	g.replays()
}

func TestGiftCanBeStolenOnce(t *testing.T) {
	g := stealGame(t, 1, 2)
	for i := 0; i < 30; i++ {
		g.act(ActStart)
		g.wait(30000)
	}
	g.phase(PhaseGift)
	g.gift("ivy")
	g.sell("ben", 25)
	g.do(pick(1))
	w := g.s.Winners[0]
	g.want("gift", w.Gift, true)
	g.want("price", w.Price, 0)
	g.want("previous holder", w.StolenFrom, "ivy")
	g.want("current holder", w.Player, "ben")
	g.has("ivy", 125)
	g.want("pot", g.s.Pot, 0)
	g.sell("ben", 20)
	g.sell("gus", 30)
	g.refused(CodeNotStealable, pick(1))
	g.do(pick(2))
	g.replays()
}

func TestNoEligibleItemAndLegacySchedule(t *testing.T) {
	g := stealGame(t)
	for i := 1; i <= 8; i++ {
		g.sell(g.s.Players[i].ID, 20)
		if i == 5 {
			g.act(ActPayout)
			g.act(ActContinue)
		}
	}
	g.replays()
	g.want("no schedule", HostView(g.s, g.now).StealNext, false)
	g.act(ActStart)
	g.want("old log", g.s.CurrentLot, 9)
	s := NewState()
	s.Players = Seat(sampleGuests(t))
	s.Queue = []int{2}
	s.Steals = []int{1}
	s.Winners = []Winner{{Lot: 1, Player: "ben", StolenFrom: "ivy"}}
	g.want("all safe", s.nextSteal(), 0)
}

func TestStealSchedule(t *testing.T) {
	for _, bad := range []string{"0", "29", "-1", "1,1", "3,2", "1,", "oops"} {
		if _, err := ParseSteals(bad); err == nil {
			t.Fatal(bad)
		}
	}
	if v, err := ParseSteals(""); err != nil || len(v) != 0 {
		t.Fatal(v, err)
	}
	if v, err := ParseSteals("8, 16,24"); err != nil || !slices.Equal(v, []int{8, 16, 24}) {
		t.Fatal(v, err)
	}
}
