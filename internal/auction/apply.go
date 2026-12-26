package auction

import (
	"maps"
	"slices"
)

// Apply returns the state after ev. It is pure: s and everything it refers to
// stay as they were, so an earlier state can be kept as an undo snapshot.
func Apply(s State, ev Event) State {
	next := s.clone()
	if reversible(ev.Type) {
		next.undo = &s
	}
	switch ev.Type {
	case EvVoiceMode:
		next.Manual = ev.Manual
	case EvInit:
		next.Steals = slices.Clone(ev.Steals)
		next.Players = Seat(ev.Players)
		next.Prizes = slices.Clone(ev.Prizes)
		next.Queue = make([]int, 0, len(ev.Prizes))
		for _, p := range ev.Prizes {
			next.Queue = append(next.Queue, p.Lot)
		}
		slices.Sort(next.Queue)

	case EvStart:
		if ev.Steal != 0 {
			next.Steal = ev.Steal
			next.LastSteal = ev.Steal
		}
		next.Queue = slices.DeleteFunc(next.Queue, func(lot int) bool { return lot == ev.Lot })
		next.CurrentLot = ev.Lot
		next.Phase = PhaseBidding
		next.DeadlineMS = ev.TimeMS + bidWindowMS

	case EvBid:
		next.VoiceLeader = ev.Voice
		next.HighBid = ev.Amount
		next.HighBidder = ev.Player
		if next.Phase != PhaseBidding || next.remaining(ev.TimeMS) <= resetWindowMS {
			next.DeadlineMS = ev.TimeMS + resetWindowMS
		}
		next.Phase = PhaseBidding

	case EvPause:
		next.pauseClock(ev.TimeMS)
	case EvResume:
		next.Paused = false
		next.DeadlineMS = ev.TimeMS + next.RemainingMS
		next.RemainingMS = 0
	case EvRestart:
		// The time the program was away does not count, only up to its last event.
		next.reopen(s.TimeMS)

	case EvMute:
		next.Muted = true
	case EvUnmute:
		next.Muted = false

	case EvGoingOnce:
		next.Phase = PhaseGoingOnce
		next.DeadlineMS = ev.TimeMS + goingStepMS
	case EvGoingTwice:
		next.Phase = PhaseGoingTwice
		next.DeadlineMS = ev.TimeMS + goingStepMS

	case EvSold:
		next.stopClock()
		if next.shortfall() > 0 {
			next.Phase = PhaseSettling
		} else {
			next.completeSale()
		}
	case EvTransfer:
		next.player(ev.From).Balance -= ev.Amount
		next.player(ev.Player).Balance += ev.Amount
	case EvSettle:
		next.completeSale()
	case EvGift:
		next.completeLot(ev.Player, 0, true)

	case EvSteal:
		next.applySteal(ev)
	case EvUnsold:
		next.stopClock()
		if next.Steal != 0 {
			next.endSteal()
			break
		}
		next.NoBid[next.CurrentLot]++
		if next.NoBid[next.CurrentLot] >= 2 {
			next.Phase = PhaseGift
		} else {
			next.moveLotToEnd()
		}
	case EvSkip:
		next.stopClock()
		if next.Steal != 0 {
			next.endSteal()
			break
		}
		next.moveLotToEnd()

	case EvPayout:
		for i := range next.Players {
			next.Players[i].Balance += ev.PerPerson
		}
		next.Pot -= ev.Total
		next.Phase = PhaseMakingChange
	case EvContinue:
		next.Payout = nil
		next.Phase = PhaseReady

	case EvUndo:
		next = s.undo.clone()
		next.Manual = s.Manual
		next.Muted = s.Muted // the sound switch is not part of the auction
		if next.clockLive() {
			// Measure what was left when the undone event happened.
			next.reopen(s.undoneAtMS)
		}
	}
	if reversible(ev.Type) {
		next.undoneAtMS = ev.TimeMS
	}
	next.Seq = ev.Seq
	next.TimeMS = ev.TimeMS
	return next
}

// reversible says whether undo steps back over an event of this type. Pausing
// and muting are switches with their own way back, so undo looks past them to
// the last thing that changed the auction.
func reversible(eventType string) bool {
	switch eventType {
	case EvSteal, EvStart, EvBid, EvSold, EvUnsold, EvSkip, EvTransfer, EvSettle, EvGift, EvPayout, EvContinue:
		return true
	}
	return false
}

func (s State) clone() State {
	s.Queue = slices.Clone(s.Queue)
	s.Players = slices.Clone(s.Players)
	s.Winners = slices.Clone(s.Winners)
	s.NoBid = maps.Clone(s.NoBid)
	return s
}

// clockLive says whether the current lot has a clock, running or paused.
func (s *State) clockLive() bool {
	return s.Phase == PhaseBidding || s.going()
}

func (s *State) going() bool {
	return s.Phase == PhaseGoingOnce || s.Phase == PhaseGoingTwice
}

// remaining is the time left on the clock, 0 when there is none.
func (s *State) remaining(nowMS int64) int64 {
	switch {
	case !s.clockLive():
		return 0
	case s.Paused:
		return s.RemainingMS
	default:
		return max(0, s.DeadlineMS-nowMS)
	}
}

func (s *State) pauseClock(nowMS int64) {
	s.RemainingMS = s.remaining(nowMS)
	s.DeadlineMS = 0
	s.Paused = true
}

// reopen brings a live lot back after an undo or a restart: open for bids,
// paused, with the time it had at atMS but never less than the late-bid window.
func (s *State) reopen(atMS int64) {
	s.pauseClock(atMS)
	s.RemainingMS = max(s.RemainingMS, resetWindowMS)
	s.Phase = PhaseBidding
}

func (s *State) stopClock() {
	s.Paused = false
	s.DeadlineMS = 0
	s.RemainingMS = 0
}

// minBid is the lowest bid the current lot takes.
func (s *State) minBid() int {
	if s.HighBidder == "" {
		return openingBid
	}
	return s.HighBid + bidStep
}

// shortfall is what the high bidder still needs to pay the high bid.
func (s *State) shortfall() int {
	if s.HighBidder == "" {
		return 0
	}
	return max(0, s.HighBid-s.player(s.HighBidder).Balance)
}

// A steal has no payee until the winner chooses an item.
func (s *State) completeSale() {
	if s.Steal != 0 {
		s.Phase = PhaseStealPick
		return
	}
	s.player(s.HighBidder).Balance -= s.HighBid
	s.Pot += s.HighBid
	s.completeLot(s.HighBidder, s.HighBid, false)
}

// completeLot records the winner and picks the next phase.
func (s *State) completeLot(playerID string, price int, gift bool) {
	p := s.prize(s.CurrentLot)
	s.Winners = append(s.Winners, Winner{
		Lot: p.Lot, Name: p.Name, Player: playerID, Price: price, Gift: gift, Contents: p.SecretContents,
	})
	s.clearLot()
	switch done := len(s.Winners); {
	case done == len(s.Prizes):
		s.Phase = PhaseTrade
	case done%payoutEvery == 0:
		s.Phase = PhasePayout
		perPerson := s.Pot / (10 * len(s.Players)) * 10
		total := perPerson * len(s.Players)
		s.Payout = &Payout{PerPerson: perPerson, Total: total, Carry: s.Pot - total}
	default:
		s.Phase = PhaseReady
	}
}

func (s *State) moveLotToEnd() {
	s.Queue = append(s.Queue, s.CurrentLot)
	s.clearLot()
	s.Phase = PhaseReady
}

func (s *State) clearLot() {
	s.CurrentLot = 0
	s.HighBid = 0
	s.HighBidder = ""
	s.VoiceLeader = false
}

// player returns the player with this id, or nil.
func (s *State) player(id string) *Player {
	for i := range s.Players {
		if s.Players[i].ID == id {
			return &s.Players[i]
		}
	}
	return nil
}

// prize returns the prize of a lot, or nil.
func (s *State) prize(lot int) *Prize {
	for i := range s.Prizes {
		if s.Prizes[i].Lot == lot {
			return &s.Prizes[i]
		}
	}
	return nil
}

func (s *State) prizesWon(playerID string) int {
	n := 0
	for _, w := range s.Winners {
		if w.Player == playerID {
			n++
		}
	}
	return n
}

// SameMoney says whether nobody's money or prizes differ between two states. A
// sale that is closed but not yet paid counts too, and so does a payout that is due.
func SameMoney(a, b State) bool {
	return a.Pot == b.Pot && a.Bank == b.Bank && a.owed() == b.owed() &&
		slices.EqualFunc(a.Players, b.Players, func(p, q Player) bool { return p.ID == q.ID && p.Balance == q.Balance }) &&
		slices.Equal(a.Winners, b.Winners)
}

type debt struct {
	player     string
	price, lot int
}

// owed is the closed sale that waits for its payment or for the choice of a steal,
// or the payout that waits to be handed out.
func (s *State) owed() debt {
	switch s.Phase {
	case PhaseSettling, PhaseStealPick:
		return debt{s.HighBidder, s.HighBid, s.CurrentLot}
	case PhasePayout:
		return debt{player: "everyone", price: s.Payout.PerPerson}
	}
	return debt{}
}

// UndoTarget returns the sequence number of the event an undo would reverse.
// Switches and clock events can intervene between that event and the undo.
func (s State) UndoTarget() int {
	if s.undo == nil {
		return 0
	}
	return s.undo.Seq + 1
}
