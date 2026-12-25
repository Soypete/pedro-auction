package auction

import "fmt"

// Decide checks a host action against the rules. It returns the events to log
// and apply, or an *APIError and no events.
func Decide(s State, c Command, nowMS int64) ([]Event, error) {
	ev, err := decide(&s, c)
	if err != nil {
		return nil, err
	}
	ev.Seq = s.Seq + 1
	ev.TimeMS = nowMS
	return []Event{ev}, nil
}

func decide(s *State, c Command) (Event, error) {
	switch c.Action {
	case ActStart:
		if s.Phase != PhaseReady || len(s.Queue) == 0 {
			return Event{}, wrongPhase(s, "start an item")
		}
		if round := s.nextSteal(); round != 0 {
			return Event{Type: EvStart, Steal: round}, nil
		}
		return Event{Type: EvStart, Lot: s.Queue[0]}, nil

	case ActBid:
		return decideBid(s, c)

	case ActPause:
		if !s.clockLive() || s.Paused {
			return Event{}, wrongPhase(s, "pause")
		}
		return Event{Type: EvPause, Lot: s.CurrentLot}, nil

	case ActResume:
		if !s.clockLive() || !s.Paused {
			return Event{}, wrongPhase(s, "resume")
		}
		return Event{Type: EvResume, Lot: s.CurrentLot}, nil

	case ActSold:
		if !s.clockLive() {
			return Event{}, wrongPhase(s, "sell")
		}
		if s.HighBidder == "" {
			return Event{}, apiErr(CodeWrongPhase, "There is no bid to sell to yet")
		}
		return soldEvent(s), nil

	case ActSteal:
		if s.Phase != PhaseStealPick {
			return Event{}, wrongPhase(s, "pick an item")
		}
		for _, option := range s.options(s.HighBidder) {
			if option.Lot == c.Lot {
				return Event{Type: EvSteal, Lot: c.Lot, From: option.Player, Player: s.HighBidder, Price: s.HighBid}, nil
			}
		}
		return Event{}, apiErr(CodeNotStealable, "Pick an available item or skip the steal")
	case ActSkip:
		if !s.clockLive() && s.Phase != PhaseStealPick {
			return Event{}, wrongPhase(s, "skip")
		}
		return Event{Type: EvSkip, Lot: s.CurrentLot}, nil

	case ActTransfer:
		return decideTransfer(s, c)

	case ActSettle:
		if s.Phase != PhaseSettling {
			return Event{}, wrongPhase(s, "settle")
		}
		if short := s.shortfall(); short > 0 {
			return Event{}, apiErr(CodeNotEnoughCash, fmt.Sprintf("Still $%d short", short))
		}
		return Event{Type: EvSettle, Lot: s.CurrentLot, Player: s.HighBidder, Price: s.HighBid}, nil

	case ActGift:
		return decideGift(s, c)

	case ActPayout:
		if s.Phase != PhasePayout {
			return Event{}, wrongPhase(s, "pay out")
		}
		p := s.Payout
		return Event{Type: EvPayout, PerPerson: p.PerPerson, Total: p.Total, Carry: p.Carry}, nil

	case ActContinue:
		if s.Phase != PhaseMakingChange {
			return Event{}, wrongPhase(s, "continue")
		}
		return Event{Type: EvContinue}, nil

	case ActMute:
		return Event{Type: EvMute}, nil
	case ActUnmute:
		return Event{Type: EvUnmute}, nil

	case ActUndo:
		if s.undo == nil {
			return Event{}, apiErr(CodeNothingToUndo, "There is nothing to undo")
		}
		return Event{Type: EvUndo}, nil
	}
	return Event{}, apiErr(CodeWrongPhase, fmt.Sprintf("Unknown action %q", c.Action))
}

func decideBid(s *State, c Command) (Event, error) {
	if !s.clockLive() {
		return Event{}, wrongPhase(s, "bid")
	}
	if s.Paused {
		return Event{}, apiErr(CodeWrongPhase, "The clock is paused. Resume before taking bids")
	}
	p := s.player(c.Player)
	if p == nil {
		return Event{}, unknownPlayer(c.Player)
	}
	if s.HighBidder == "" && c.Amount < openingBid {
		return Event{}, apiErr(CodeBidTooLow, fmt.Sprintf("Bids start at $%d", openingBid))
	}
	if c.Amount%bidStep != 0 {
		return Event{}, apiErr(CodeBadStep, fmt.Sprintf("Bids go up in steps of $%d", bidStep))
	}
	if c.Amount <= s.HighBid { // both are multiples of the step
		return Event{}, apiErr(CodeBidTooLow, fmt.Sprintf("The next bid must be at least $%d", s.minBid()))
	}
	if c.Amount > p.Balance && !c.Override {
		return Event{}, apiErr(CodeOverBalance, fmt.Sprintf("%s has $%d", p.Name, p.Balance))
	}
	return Event{Type: EvBid, Lot: s.CurrentLot, Player: p.ID, Amount: c.Amount, Override: c.Override}, nil
}

func decideTransfer(s *State, c Command) (Event, error) {
	if s.Phase != PhaseSettling {
		return Event{}, wrongPhase(s, "chip in")
	}
	from := s.player(c.From)
	if from == nil {
		return Event{}, unknownPlayer(c.From)
	}
	if c.Player != s.HighBidder || from.ID == s.HighBidder {
		return Event{}, apiErr(CodeUnknownPlayer, "Chip in from another player to "+s.player(s.HighBidder).Name)
	}
	if c.Amount <= 0 || c.Amount%5 != 0 {
		return Event{}, apiErr(CodeBadStep, "Chip in a multiple of $5")
	}
	if c.Amount > from.Balance {
		return Event{}, apiErr(CodeNotEnoughCash, fmt.Sprintf("%s has $%d", from.Name, from.Balance))
	}
	return Event{Type: EvTransfer, Lot: s.CurrentLot, From: from.ID, Player: c.Player, Amount: c.Amount}, nil
}

func decideGift(s *State, c Command) (Event, error) {
	if s.Phase != PhaseGift {
		return Event{}, wrongPhase(s, "give a gift")
	}
	p := s.player(c.Player)
	if p == nil {
		return Event{}, unknownPlayer(c.Player)
	}
	if s.prizesWon(p.ID) > 0 && len(s.noPrize()) > 0 {
		return Event{}, apiErr(CodeUnknownPlayer, "Pick someone who has no prize yet")
	}
	return Event{Type: EvGift, Lot: s.CurrentLot, Player: p.ID, Gift: true}, nil
}

// Tick returns the event that is due by nowMS, if any: going once, going twice,
// sold, or no bids.
func Tick(s State, nowMS int64) []Event {
	if !s.clockLive() || s.Paused || nowMS < s.DeadlineMS {
		return nil
	}
	var ev Event
	switch {
	case s.HighBidder == "":
		ev = Event{Type: EvUnsold, Lot: s.CurrentLot}
	case s.Phase == PhaseBidding:
		ev = Event{Type: EvGoingOnce, Lot: s.CurrentLot}
	case s.Phase == PhaseGoingOnce:
		ev = Event{Type: EvGoingTwice, Lot: s.CurrentLot}
	default:
		ev = soldEvent(&s)
	}
	ev.Seq = s.Seq + 1
	ev.TimeMS = nowMS
	return []Event{ev}
}

// Restart returns the event to add after replaying a log, if any: a lot that
// was live comes back open for bids and paused.
func Restart(s State, nowMS int64) []Event {
	if !s.clockLive() {
		return nil
	}
	return []Event{{Seq: s.Seq + 1, TimeMS: nowMS, Type: EvRestart, Lot: s.CurrentLot}}
}

func soldEvent(s *State) Event {
	return Event{Type: EvSold, Lot: s.CurrentLot, Player: s.HighBidder, Price: s.HighBid}
}

func wrongPhase(s *State, what string) error {
	return apiErr(CodeWrongPhase, fmt.Sprintf("Cannot %s now (%s)", what, s.Phase))
}

func unknownPlayer(id string) error {
	return apiErr(CodeUnknownPlayer, fmt.Sprintf("There is no player %q", id))
}
