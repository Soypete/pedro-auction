// Package auction holds the rules: the money, the clock and the winners. It is
// pure code. Decide and Tick turn a command or the time into events, Apply turns
// an event into the next state, and nothing here reads a clock or a file.
package auction

// Phases. "paused" is a separate bool on State, not a phase.
const (
	PhaseStealPick    = "steal_pick"
	PhaseReady        = "ready"
	PhaseBidding      = "bidding"
	PhaseGoingOnce    = "going_once"
	PhaseGoingTwice   = "going_twice"
	PhaseSettling     = "settling"
	PhaseGift         = "gift"
	PhasePayout       = "payout"
	PhaseMakingChange = "making_change"
	PhaseTrade        = "trade"
)

// Event types. The log is append-only; one JSON line per event.
const (
	EvVoiceMode  = "voice_mode"
	EvInit       = "init"
	EvSteal      = "steal"
	EvStart      = "start"
	EvBid        = "bid"
	EvPause      = "pause"
	EvResume     = "resume"
	EvSold       = "sold"
	EvGift       = "gift"
	EvUnsold     = "unsold"
	EvSkip       = "skip"
	EvTransfer   = "transfer"
	EvSettle     = "settle"
	EvPayout     = "payout"
	EvContinue   = "continue"
	EvMute       = "mute"
	EvUnmute     = "unmute"
	EvUndo       = "undo"
	EvGoingOnce  = "going_once"
	EvGoingTwice = "going_twice"
	EvRestart    = "restart" // the program came back with a lot live
)

// Host actions accepted by Decide.
const (
	ActSteal    = "steal"
	ActStart    = "start"
	ActBid      = "bid"
	ActPause    = "pause"
	ActResume   = "resume"
	ActSold     = "sold"
	ActUndo     = "undo"
	ActSkip     = "skip"
	ActTransfer = "transfer"
	ActSettle   = "settle"
	ActGift     = "gift"
	ActPayout   = "payout"
	ActContinue = "continue"
	ActMute     = "mute"
	ActUnmute   = "unmute"
)

// Clock windows in milliseconds.
const (
	bidWindowMS   = 30000 // a fresh lot bids for 30s
	resetWindowMS = 10000 // a late bid, an undo or a restart leaves at least 10s
	goingStepMS   = 2000  // going once / going twice each last 2s
)

// openingBid is the lowest first bid on a lot; bidStep is the smallest raise, and
// every bid is a multiple of it.
const (
	openingBid = 20
	bidStep    = 5
)

// payoutEvery is how many completed lots there are between payouts.
const payoutEvery = 5

// API error codes (contract).
const (
	CodeNotStealable  = "not_stealable"
	CodeOverBalance   = "over_balance"
	CodeBidTooLow     = "bid_too_low"
	CodeBadStep       = "bad_step"
	CodeWrongPhase    = "wrong_phase"
	CodeUnknownPlayer = "unknown_player"
	CodeNotEnoughCash = "not_enough_cash"
	CodeNothingToUndo = "nothing_to_undo"
)

// APIError is a rule violation returned by Decide.
type APIError struct {
	Code    string
	Message string
}

func (e *APIError) Error() string { return e.Message }

func apiErr(code, msg string) error { return &APIError{Code: code, Message: msg} }

// Prize is one lot. SecretContents must never reach the room view before the lot is sold.
type Prize struct {
	Lot            int    `json:"lot"`
	Name           string `json:"name"`
	Wrapped        bool   `json:"wrapped"`
	SecretContents string `json:"secret_contents"`
	Clue           string `json:"clue"`
}

// Player is one bidder. Prizes won are counted from State.Winners.
type Player struct {
	ID         string
	Name       string
	SoundsLike []string
	Balance    int
}

// Winner records a sold or gifted lot.
type Winner struct {
	StolenFrom string `json:"stolen_from,omitempty"`
	StolenFor  int    `json:"stolen_for,omitempty"`
	Lot        int    `json:"lot"`
	Name       string `json:"name"`
	Player     string `json:"player"`
	Price      int    `json:"price"`
	Gift       bool   `json:"gift"`
	Contents   string `json:"contents"`
}

// Payout is one split of the pot among all players.
type Payout struct {
	PerPerson int `json:"per_person"`
	Total     int `json:"total"`
	Carry     int `json:"carry"`
}

// Event is one logged line. Optional fields use omitempty.
type Event struct {
	Voice     bool    `json:"voice,omitempty"`
	Manual    bool    `json:"manual,omitempty"`
	Steals    []int   `json:"steals,omitempty"`
	Steal     int     `json:"steal,omitempty"`
	Seq       int     `json:"seq"`
	TimeMS    int64   `json:"time_ms"`
	Type      string  `json:"type"`
	Lot       int     `json:"lot,omitempty"`
	Player    string  `json:"player,omitempty"`
	From      string  `json:"from,omitempty"`
	Amount    int     `json:"amount,omitempty"`
	Override  bool    `json:"override,omitempty"`
	Price     int     `json:"price,omitempty"`
	Gift      bool    `json:"gift,omitempty"`
	PerPerson int     `json:"per_person,omitempty"`
	Total     int     `json:"total,omitempty"`
	Carry     int     `json:"carry,omitempty"`
	Prizes    []Prize `json:"prizes,omitempty"`
	Players   []Guest `json:"players,omitempty"`
}

// Command is one host action.
type Command struct {
	Action   string
	Player   string
	From     string
	Amount   int
	Override bool
	Lot      int
}

// Suggestion is a (future) mic bid suggestion. Null until the mic step.
type Suggestion struct {
	Amount int    `json:"amount"`
	Text   string `json:"text"`
	AtMS   int64  `json:"at_ms"`
}

// State is the full auction state, rebuilt by replaying events. Treat it as
// immutable: Apply returns a new one and never changes the old one.
type State struct {
	Manual      bool // Voice commands require a tap when set.
	VoiceLeader bool
	Steals      []int // completed item counts from init
	LastSteal   int   // latest round started, even when skipped
	Steal       int   // active round, zero for regular items
	Prizes      []Prize
	Queue       []int // lots still to come, next first
	CurrentLot  int   // 0 when no lot is live
	Players     []Player
	Bank        int
	Pot         int
	Phase       string
	Paused      bool
	Muted       bool
	HighBid     int
	HighBidder  string
	// The clock: DeadlineMS while it runs, RemainingMS while it is paused.
	DeadlineMS  int64
	RemainingMS int64
	Winners     []Winner
	NoBid       map[int]int // rounds without a bid, by lot
	Payout      *Payout     // set in the payout and making_change phases
	Suggestion  *Suggestion
	Seq         int
	TimeMS      int64 // time of the last event

	// undo is the state to go back to: the one before the last reversible event.
	// States are immutable, so keeping the old one is a complete snapshot.
	undo       *State
	undoneAtMS int64 // when that event happened
}

// NewState returns the state before the init event, which brings the players and
// the prizes.
func NewState() State {
	return State{
		Players: []Player{},
		Bank:    700,
		Phase:   PhaseReady,
		NoBid:   map[int]int{},
		Prizes:  []Prize{},
		Queue:   []int{},
		Winners: []Winner{},
	}
}
