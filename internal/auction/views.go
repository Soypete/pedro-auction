package auction

import "slices"

// Room is the public state, for the TV. No field of it can carry the contents
// of an unsold lot, a balance, or who has no prize.
type Room struct {
	Steal       *StealRound `json:"steal"`
	Phase       string      `json:"phase"`
	Paused      bool        `json:"paused"`
	Muted       bool        `json:"muted"`
	NowMS       int64       `json:"now_ms"`
	DeadlineMS  int64       `json:"deadline_ms"`
	RemainingMS int64       `json:"remaining_ms"`
	Completed   int         `json:"completed"`
	TotalLots   int         `json:"total_lots"`
	Lot         *RoomLot    `json:"lot"`
	HighBid     int         `json:"high_bid"`
	HighBidder  string      `json:"high_bidder"`
	Pot         int         `json:"pot"`
	Payout      *Payout     `json:"payout"`
	Winners     []Winner    `json:"winners"`
}

// RoomLot is what everyone may know about the lot being sold.
type RoomLot struct {
	Number  int    `json:"number"`
	Name    string `json:"name"`
	Wrapped bool   `json:"wrapped"`
	Clue    string `json:"clue"`
}

// Host is the room state plus what only the host may see.
type Host struct {
	StealNext bool          `json:"steal_next"`
	Stealable []StealOption `json:"stealable"`
	Room
	Players    []HostPlayer `json:"players"`
	Bank       int          `json:"bank"`
	MinBid     int          `json:"min_bid"`
	Shortfall  int          `json:"shortfall"`
	NoPrize    []string     `json:"no_prize"`
	CanUndo    bool         `json:"can_undo"`
	Upcoming   []int        `json:"upcoming"`
	Suggestion *Suggestion  `json:"suggestion"`
}

// HostPlayer is one player button. Prizes is how many lots the player has won.
type HostPlayer struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	SoundsLike []string `json:"sounds_like,omitempty"`
	Balance    int      `json:"balance"`
	Prizes     int      `json:"prizes"`
}

// RoomView builds the public state.
func RoomView(s State, nowMS int64) Room {
	r := Room{
		Phase:       s.Phase,
		Paused:      s.Paused,
		Muted:       s.Muted,
		NowMS:       nowMS,
		RemainingMS: s.remaining(nowMS),
		Completed:   len(s.Winners),
		TotalLots:   len(s.Prizes),
		HighBid:     s.HighBid,
		HighBidder:  s.HighBidder,
		Pot:         s.Pot,
		Payout:      s.Payout,
		Winners:     append([]Winner{}, s.Winners...),
	}
	if s.Steal != 0 {
		r.Steal = &StealRound{Number: s.Steal, Total: len(s.Steals)}
	}
	if s.clockLive() {
		r.DeadlineMS = s.DeadlineMS
		if s.Paused {
			// A paused clock ends "remaining" from now; 0 would mean no clock.
			r.DeadlineMS = nowMS + s.RemainingMS
		}
	}
	if p := s.prize(s.CurrentLot); p != nil {
		r.Lot = &RoomLot{Number: p.Lot, Name: p.Name, Wrapped: p.Wrapped, Clue: p.Clue}
	}
	return r
}

// HostView builds the host page's state.
func HostView(s State, nowMS int64) Host {
	h := Host{
		StealNext: s.nextSteal() != 0, Stealable: []StealOption{},
		Room:       RoomView(s, nowMS),
		Players:    make([]HostPlayer, 0, len(s.Players)),
		Bank:       s.Bank,
		MinBid:     s.minBid(),
		NoPrize:    s.noPrize(),
		CanUndo:    s.undo != nil,
		Upcoming:   slices.Concat([]int{}, s.Queue),
		Suggestion: s.Suggestion,
	}
	for _, p := range s.Players {
		h.Players = append(h.Players, HostPlayer{ID: p.ID, Name: p.Name, SoundsLike: p.SoundsLike, Balance: p.Balance, Prizes: s.prizesWon(p.ID)})
	}
	if s.Phase == PhaseStealPick {
		h.Stealable = s.options(s.HighBidder)
	}
	if s.Phase == PhaseSettling {
		h.Shortfall = s.shortfall()
	}
	return h
}

// noPrize lists the names of the players who have won nothing, in player order.
func (s *State) noPrize() []string {
	names := []string{}
	for _, p := range s.Players {
		if s.prizesWon(p.ID) == 0 {
			names = append(names, p.Name)
		}
	}
	return names
}
