package auction

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func secret(lot int) string { return fmt.Sprintf("SECRET-%02d-CONTENTS", lot) }

func testPrizes() []Prize {
	var ps []Prize
	for lot := 1; lot <= 29; lot++ {
		ps = append(ps, Prize{Lot: lot, Name: fmt.Sprint("Prize ", lot), Wrapped: lot%2 == 0, SecretContents: secret(lot), Clue: "hm"})
	}
	return ps
}

// game applies events one by one and checks after each what must always hold.
type game struct {
	t   *testing.T
	s   State
	now int64
	log []Event
}

func newGame(t *testing.T) *game {
	t.Parallel()
	g := &game{t: t, s: NewState(), now: 1_000_000}
	g.apply(Event{Seq: 1, TimeMS: g.now, Type: EvInit, Players: sampleGuests(t), Prizes: testPrizes()})
	return g
}

func (g *game) apply(evs ...Event) {
	g.t.Helper()
	for _, ev := range evs {
		if ev.Seq != len(g.log)+1 {
			g.t.Fatalf("%+v: want seq %d", ev, len(g.log)+1)
		}
		g.log = append(g.log, ev)
		old, before := g.s, snapshot(g.s)
		g.s = Apply(old, ev)
		if !reflect.DeepEqual(snapshot(old), before) {
			g.t.Fatalf("%s changed the state it was applied to", ev.Type)
		}
		g.check(ev.Type)
	}
}

// snapshot copies a state and the one undo goes back to, sharing nothing that
// Apply could change. It does not use State.clone, which is under test.
func snapshot(s State) [2]State {
	var both [2]State
	for i, from := range []*State{&s, s.undo} {
		if from == nil {
			continue
		}
		c := *from
		c.undo = nil
		c.Prizes = slices.Clone(c.Prizes)
		c.Queue = slices.Clone(c.Queue)
		c.Players = slices.Clone(c.Players)
		c.Winners = slices.Clone(c.Winners)
		c.NoBid = maps.Clone(c.NoBid)
		if c.Payout != nil {
			p := *c.Payout
			c.Payout = &p
		}
		both[i] = c
	}
	return both
}

// dump prints a state and the one undo goes back to.
func dump(s State) string {
	undo := s.undo
	s.undo = nil
	out := fmt.Sprintf("%+v", s)
	if undo != nil {
		u := *undo
		u.undo = nil
		out += fmt.Sprintf("\n%+v", u)
	}
	return out
}

func (g *game) check(after string) {
	g.t.Helper()
	total := g.s.Pot + g.s.Bank
	for _, p := range g.s.Players {
		if p.Balance < 0 {
			g.t.Fatalf("after %s %s has %d", after, p.ID, p.Balance)
		}
		total += p.Balance
	}
	if total != 3600 {
		g.t.Fatalf("after %s the money adds up to %d", after, total)
	}
	room, err := json.Marshal(RoomView(g.s, g.now))
	if err != nil {
		g.t.Fatal(err)
	}
	for _, p := range g.s.Prizes {
		done := slices.ContainsFunc(g.s.Winners, func(w Winner) bool { return w.Lot == p.Lot })
		if strings.Contains(string(room), p.SecretContents) != done {
			g.t.Fatalf("after %s: lot %d done is %t, room is %s", after, p.Lot, done, room)
		}
	}
}

func (g *game) try(c Command) string {
	g.t.Helper()
	evs, err := Decide(g.s, c, g.now)
	var rule *APIError
	if errors.As(err, &rule) {
		return rule.Code
	}
	g.apply(evs...)
	return ""
}

func (g *game) do(c Command) {
	g.t.Helper()
	if code := g.try(c); code != "" {
		g.t.Fatalf("%+v refused with %s in %s", c, code, g.s.Phase)
	}
}

func (g *game) refused(code string, c Command) {
	g.t.Helper()
	if got := g.try(c); got != code {
		g.t.Fatalf("%+v: got %q, want %q", c, got, code)
	}
}

func (g *game) act(name string)            { g.t.Helper(); g.do(Command{Action: name}) }
func (g *game) bid(player string, amt int) { g.t.Helper(); g.do(bidCmd(player, amt)) }
func (g *game) over(player string, amt int) {
	g.t.Helper()
	c := bidCmd(player, amt)
	c.Override = true
	g.do(c)
}
func (g *game) sell(player string, amt int) {
	g.t.Helper()
	g.act(ActStart)
	g.bid(player, amt)
	g.act(ActSold)
}
func (g *game) gift(player string)            { g.t.Helper(); g.do(Command{Action: ActGift, Player: player}) }
func (g *game) chip(from, to string, amt int) { g.t.Helper(); g.do(chipCmd(from, to, amt)) }

func bidCmd(player string, amt int) Command {
	return Command{Action: ActBid, Player: player, Amount: amt}
}

func chipCmd(from, to string, amt int) Command {
	return Command{Action: ActTransfer, From: from, Player: to, Amount: amt}
}

func (g *game) wait(ms int64) {
	g.t.Helper()
	for end := g.now + ms; g.now < end; {
		g.now += min(100, end-g.now)
		g.apply(Tick(g.s, g.now)...)
	}
}

func (g *game) want(what string, got, want any) {
	g.t.Helper()
	if !reflect.DeepEqual(got, want) {
		g.t.Fatalf("%s is %v, want %v", what, got, want)
	}
}

func (g *game) phase(want string) { g.t.Helper(); g.want("phase", g.s.Phase, want) }
func (g *game) left(want int64) {
	g.t.Helper()
	g.want("time left", RoomView(g.s, g.now).RemainingMS, want)
}
func (g *game) has(id string, m int) {
	g.t.Helper()
	g.want(id+"'s balance", g.s.player(id).Balance, m)
}

// undoRestores undoes the last action and compares everything but the clock
// and the counters with the state before it.
func (g *game) undoRestores(before State) {
	g.t.Helper()
	g.act(ActUndo)
	after := g.s
	for _, s := range []*State{&before, &after} {
		if s.clockLive() {
			s.Phase, s.Paused = PhaseBidding, true
		}
		s.DeadlineMS, s.RemainingMS, s.Seq, s.TimeMS = 0, 0, 0, 0
	}
	if !reflect.DeepEqual(before, after) {
		g.t.Fatalf("undo gave\n%s\nwant\n%s", dump(after), dump(before))
	}
	if g.s.clockLive() && (!g.s.Paused || g.s.RemainingMS < 10000) {
		g.t.Fatalf("live lot after undo: paused %t with %d ms", g.s.Paused, g.s.RemainingMS)
	}
}

func TestBidRulesAndTies(t *testing.T) {
	g := newGame(t)
	g.refused(CodeWrongPhase, bidCmd("nora", 5))
	g.act(ActStart)
	g.refused(CodeWrongPhase, Command{Action: ActSold})
	g.refused(CodeWrongPhase, Command{Action: "explode"})
	for _, amt := range []int{-5, 0, 5, 15, 19} {
		g.refused(CodeBidTooLow, bidCmd("nora", amt))
	}
	g.refused(CodeBadStep, bidCmd("nora", 22))
	g.refused(CodeUnknownPlayer, bidCmd("nobody", 20))
	g.want("min bid", HostView(g.s, g.now).MinBid, 20)
	g.bid("nora", 20)
	g.want("min bid", HostView(g.s, g.now).MinBid, 25)
	g.refused(CodeBidTooLow, bidCmd("gus", 20))
	g.refused(CodeBidTooLow, bidCmd("gus", 15))
	g.want("high bidder", g.s.HighBidder, "nora")
	g.bid("gus", 25)
	g.want("high bidder", g.s.HighBidder, "gus")
}

// Logs from before the opening bid went up to $20 hold bids from $5.
func TestOldLogWithFiveDollarBidReplays(t *testing.T) {
	g := newGame(t)
	g.act(ActStart)
	g.apply(Event{Seq: 3, TimeMS: g.now, Type: EvBid, Lot: 1, Player: "nora", Amount: 5})
	g.replays()
	g.want("min bid", HostView(g.s, g.now).MinBid, 10)
	g.bid("gus", 10)
	g.act(ActSold)
	g.has("gus", 90)
	g.replays()
}

func TestLateBidResetsTheClock(t *testing.T) {
	g := newGame(t)
	g.act(ActStart)
	g.left(30000)
	g.wait(19900)
	g.bid("nora", 20)
	g.left(10100) // more than 10 seconds left: no reset
	g.wait(100)
	g.bid("gus", 25)
	g.left(10000)
	g.wait(9900)
	g.bid("nora", 30)
	g.left(10000)
}

func TestGoingOnceTwiceSold(t *testing.T) {
	g := newGame(t)
	g.act(ActStart)
	g.bid("nora", 20)
	g.wait(30000)
	g.phase(PhaseGoingOnce)
	g.bid("gus", 25)
	g.phase(PhaseBidding)
	g.left(10000)
	g.wait(12000)
	g.phase(PhaseGoingTwice)
	g.bid("nora", 30)
	g.phase(PhaseBidding)
	g.left(10000)
	g.wait(13900)
	g.phase(PhaseGoingTwice)
	g.wait(100)
	g.phase(PhaseReady)
	g.want("winner", g.s.Winners[0], Winner{Lot: 1, Name: "Prize 1", Player: "nora", Price: 30, Contents: secret(1)})
	g.has("nora", 70)
	g.want("pot", g.s.Pot, 30)
}

func TestPauseKeepsTheTimeLeft(t *testing.T) {
	g := newGame(t)
	g.refused(CodeWrongPhase, Command{Action: ActPause})
	g.act(ActStart)
	g.wait(12000)
	g.refused(CodeWrongPhase, Command{Action: ActResume})
	g.act(ActPause)
	g.wait(500000)
	g.left(18000)
	g.want("deadline while paused", RoomView(g.s, g.now).DeadlineMS, g.now+18000)
	g.refused(CodeWrongPhase, bidCmd("nora", 5))
	g.refused(CodeWrongPhase, Command{Action: ActPause})
	g.act(ActResume)
	g.left(18000)
	g.wait(17900)
	g.phase(PhaseBidding)
	g.wait(100)
	g.phase(PhaseReady)
	g.want("deadline without a lot", RoomView(g.s, g.now).DeadlineMS, int64(0))
}

func TestPooledCash(t *testing.T) {
	g := newGame(t)
	g.act(ActStart)
	g.refused(CodeOverBalance, bidCmd("ivy", 105))
	g.refused(CodeWrongPhase, chipCmd("ben", "ivy", 5))
	g.over("ivy", 160)
	beforeSale := g.s
	g.act(ActSold)
	g.phase(PhaseSettling)
	g.has("ivy", 100)
	g.refused(CodeNotEnoughCash, Command{Action: ActSettle})
	g.refused(CodeUnknownPlayer, chipCmd("nobody", "ivy", 10))
	g.refused(CodeUnknownPlayer, chipCmd("ben", "beatrix", 10))
	g.refused(CodeUnknownPlayer, chipCmd("ivy", "ivy", 10))
	g.refused(CodeBadStep, chipCmd("ben", "ivy", -10))
	g.refused(CodeBadStep, chipCmd("ben", "ivy", 3))
	g.refused(CodeNotEnoughCash, chipCmd("ben", "ivy", 105))
	beforeBen := g.s
	g.chip("ben", "ivy", 40)
	g.want("shortfall", HostView(g.s, g.now).Shortfall, 20)
	beforeBeatrix := g.s
	g.chip("beatrix", "ivy", 20)
	beforeSettle := g.s
	g.act(ActSettle)
	g.phase(PhaseReady)
	g.has("ivy", 0)
	g.has("ben", 60)
	g.has("beatrix", 80)
	g.want("pot", g.s.Pot, 160)
	g.want("shortfall", HostView(g.s, g.now).Shortfall, 0)
	// All the way back, one step at a time.
	g.undoRestores(beforeSettle)
	g.undoRestores(beforeBeatrix)
	g.undoRestores(beforeBen)
	g.undoRestores(beforeSale)
	g.has("ben", 100)
}

func TestUnsoldTwiceThenGift(t *testing.T) {
	g := newGame(t)
	g.act(ActStart)
	g.wait(29900)
	beforeEnd := g.s
	g.wait(100)
	g.phase(PhaseReady)
	g.want("next lot", g.s.Queue[0], 2)
	g.want("last lot", g.s.Queue[28], 1)
	g.undoRestores(beforeEnd)
	g.act(ActResume)
	g.wait(10000)
	for i := range 28 {
		g.sell(g.s.Players[i%28].ID, 20) // everyone but penelope
		g.skipPayout()
	}
	g.act(ActStart)
	g.want("lot", g.s.CurrentLot, 1)
	g.wait(30000)
	g.phase(PhaseGift)
	g.want("lot being given", g.s.CurrentLot, 1)
	for _, c := range []Command{{Action: ActStart}, {Action: ActSkip}, bidCmd("nora", 5)} {
		g.refused(CodeWrongPhase, c)
	}
	g.refused(CodeUnknownPlayer, Command{Action: ActGift, Player: "nobody"})
	g.refused(CodeUnknownPlayer, Command{Action: ActGift, Player: "nora"})
	beforeGift, pot := g.s, g.s.Pot
	g.gift("penelope")
	g.want("winner", g.s.Winners[28], Winner{Lot: 1, Name: "Prize 1", Player: "penelope", Gift: true, Contents: secret(1)})
	g.want("pot", g.s.Pot, pot)
	g.phase(PhaseTrade)
	g.want("no prize", HostView(g.s, g.now).NoPrize, []string{})
	g.undoRestores(beforeGift)
	g.want("no prize", HostView(g.s, g.now).NoPrize, []string{"Penelope"})
}

func TestGiftToAnyoneWhenAllHaveAPrize(t *testing.T) {
	g := newGame(t)
	// Not reachable with 29 lots for 29 players, but the contract covers it.
	for _, p := range g.s.Players {
		g.s.Winners = append(g.s.Winners, Winner{Player: p.ID})
	}
	g.s.Phase, g.s.CurrentLot = PhaseGift, 3
	if _, err := Decide(g.s, Command{Action: ActGift, Player: "nora"}, g.now); err != nil {
		t.Fatal(err)
	}
}

func (g *game) skipPayout() {
	g.t.Helper()
	if g.s.Phase == PhasePayout {
		g.act(ActPayout)
		g.act(ActContinue)
	}
}

func TestSkip(t *testing.T) {
	g := newGame(t)
	g.refused(CodeWrongPhase, Command{Action: ActSkip})
	g.act(ActStart)
	g.bid("nora", 50)
	before := g.s
	g.act(ActSkip)
	g.phase(PhaseReady)
	g.want("last lot", g.s.Queue[28], 1)
	g.want("high bid", g.s.HighBid, 0)
	g.want("no-bid rounds", g.s.NoBid[1], 0)
	g.has("nora", 100)
	g.undoRestores(before)
	g.want("high bidder", g.s.HighBidder, "nora")
}

func TestPayouts(t *testing.T) {
	g := newGame(t)
	for _, who := range []string{"nora", "gus", "felix", "jasper", "ben"} {
		g.phase(PhaseReady)
		g.sell(who, 55)
	}
	// $275: under $290, so it only grows.
	g.phase(PhasePayout)
	g.want("payout", g.s.Payout, &Payout{Carry: 275})
	g.refused(CodeWrongPhase, Command{Action: ActStart})
	g.act(ActPayout)
	g.want("pot", g.s.Pot, 275)
	g.phase(PhaseMakingChange)
	g.refused(CodeWrongPhase, Command{Action: ActStart})
	g.act(ActContinue)

	for _, who := range []string{"desmond", "ingrid", "beatrix", "silas", "stella"} {
		g.sell(who, 75)
	}
	// $650: $20 each is $580, and $70 carries.
	want := &Payout{PerPerson: 20, Total: 580, Carry: 70}
	g.want("payout", g.s.Payout, want)
	before := g.s
	g.act(ActPayout)
	g.want("pot", g.s.Pot, 70)
	g.want("payout while making change", g.s.Payout, want)
	g.has("desmond", 45)
	g.has("nora", 65)
	g.has("winnie", 120)
	g.want("bank", g.s.Bank, 700)
	g.undoRestores(before)
	g.has("winnie", 100)
	g.act(ActPayout)
	before = g.s
	g.act(ActContinue)
	if g.s.Payout != nil {
		t.Fatal("payout is still set after making change")
	}
	g.undoRestores(before)
	g.phase(PhaseMakingChange)
}

func TestUndoBidAndSale(t *testing.T) {
	g := newGame(t)
	g.refused(CodeNothingToUndo, Command{Action: ActUndo})
	g.act(ActStart)
	g.wait(5000)
	first := g.s
	g.bid("nora", 20)
	g.wait(3000)
	second := g.s
	g.bid("gus", 25)
	g.wait(60000)
	g.phase(PhaseReady)
	g.act(ActMute)
	g.act(ActUndo)
	g.want("still muted", g.s.Muted, true)
	g.act(ActUnmute)
	g.want("high bidder", g.s.HighBidder, "gus")
	g.phase(PhaseBidding)
	g.left(10000)
	g.act(ActResume) // a switch, so undo looks past it
	g.undoRestores(second)
	g.left(22000) // what was left when gus bid
	g.undoRestores(first)
	g.left(25000)
	g.act(ActUndo) // the start
	g.phase(PhaseReady)
	g.want("next lot", g.s.Queue[0], 1)
	g.refused(CodeNothingToUndo, Command{Action: ActUndo})
	g.sell("nora", 20)
}

func TestRestart(t *testing.T) {
	g := newGame(t)
	restart := func(away int64) {
		t.Helper()
		g.replays()
		g.now += away
		g.apply(Restart(g.s, g.now)...)
	}
	n := len(g.log)
	restart(1000)
	g.want("events added with no lot live", len(g.log)-n, 0)

	g.act(ActStart)
	g.wait(4000)
	g.bid("nora", 20)
	g.wait(3000)
	restart(3_600_000)
	g.want("paused", g.s.Paused, true)
	g.want("high bidder", g.s.HighBidder, "nora")
	g.left(26000)
	g.act(ActResume)
	g.wait(28000)
	g.phase(PhaseGoingTwice)
	restart(1000)
	g.phase(PhaseBidding)
	g.left(10000)
	restart(1000) // twice in a row
	g.left(10000)
	g.act(ActResume)
	g.wait(14000)
	g.phase(PhaseReady)
	g.want("undo after restarts", HostView(g.s, g.now).CanUndo, true)
}

// replays rebuilds the state from the log, by way of JSON as on disk.
func (g *game) replays() {
	g.t.Helper()
	data, err := json.Marshal(g.log)
	if err != nil {
		g.t.Fatal(err)
	}
	var log []Event
	if err := json.Unmarshal(data, &log); err != nil {
		g.t.Fatal(err)
	}
	s := NewState()
	for _, ev := range log {
		s = Apply(s, ev)
	}
	if !reflect.DeepEqual(s, g.s) {
		g.t.Fatalf("replay gave\n%s\nwant\n%s", dump(s), dump(g.s))
	}
}

// TestRandomPlay plays whole auctions with random taps, legal or not.
func TestRandomPlay(t *testing.T) {
	for seed := range uint64(20) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			g := newGame(t)
			r := rand.New(rand.NewPCG(seed, 1))
			actions := []string{ActStart, ActStart, ActBid, ActBid, ActBid, ActBid, ActBid, ActPause, ActResume, ActResume,
				ActSold, ActUndo, ActSkip, ActTransfer, ActTransfer, ActSettle, ActGift, ActPayout, ActContinue, ActMute}
			who := func() string { return g.s.Players[r.IntN(29)].ID }
			steps := 0
			for ; g.s.Phase != PhaseTrade && steps < 20000; steps++ {
				c := Command{Action: actions[r.IntN(len(actions))], Player: who(), From: who(), Override: r.IntN(4) == 0}
				c.Amount = g.s.minBid() - 5 + 5*r.IntN(5)
				if c.Action == ActTransfer {
					c.Player, c.Amount = g.s.HighBidder, 5*r.IntN(8)
				}
				g.try(c)
				switch r.IntN(40) {
				case 0:
					g.wait(35000)
				case 1:
					g.apply(Restart(g.s, g.now)...)
				default:
					g.wait(int64(r.IntN(1500)))
				}
			}
			g.phase(PhaseTrade)
			lots := map[int]bool{}
			for _, w := range g.s.Winners {
				lots[w.Lot] = true
			}
			g.want("different lots won", len(lots), 29)
			g.replays()
			t.Logf("%d steps, %d events", steps, len(g.log))
		})
	}
}

func TestLoadPrizes(t *testing.T) {
	t.Parallel()
	const header = "lot,name,wrapped,secret_contents,clue\n"
	row := func(lot int) string { return fmt.Sprintf("%d,Prize %d,TRUE,%s,\"a, b\"\r\n", lot, lot, secret(lot)) }
	var rows string
	for lot := 29; lot > 1; lot-- {
		rows += row(lot)
	}
	ps, err := LoadPrizes(strings.NewReader("\ufeff" + header + rows + row(1)))
	if err != nil {
		t.Fatal(err)
	}
	if want := (Prize{Lot: 29, Name: "Prize 29", Wrapped: true, SecretContents: secret(29), Clue: "a, b"}); len(ps) != 29 || ps[0] != want {
		t.Fatalf("got %d prizes, first %+v", len(ps), ps[0])
	}
	for name, file := range map[string]string{
		"empty":        "",
		"header":       "lot,name\n" + rows + row(1),
		"missing lot":  header + rows,
		"twice":        header + rows + row(2),
		"lot 30":       header + rows + row(30),
		"wrapped":      header + rows + "1,Box,maybe,Gum,hm\n",
		"no name":      header + rows + "1,,true,Gum,hm\n",
		"no contents":  header + rows + "1,Box,true,,hm\n",
		"name leaks":   header + rows + "1,Box of gum,true,Gum,hm\n",
		"clue leaks":   header + rows + "1,Box,true,Gum,It is GUM\n",
		"extra column": header + rows + "1,Box,true,Gum,hm,hm\n",
	} {
		if _, err := LoadPrizes(strings.NewReader(file)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
