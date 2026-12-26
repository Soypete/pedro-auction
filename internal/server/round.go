package server

import (
	"strings"

	"github.com/Soypete/pedro-auction/internal/auction"
)

// Pi needs seconds, and the auction does not wait. So everything he is asked is
// bound to the auction as it was then, and he may act only while it still is.

// round counts the changes that make an earlier request outdated.
type round struct {
	number int
	since  int64
}

// asOf is the auction that a request was made for.
type asOf struct {
	round, bid int
	bidder     string
}

func (a *Auction) newRound(now int64) {
	a.pedro.round.number++
	a.pedro.round.since = now
	if strings.HasPrefix(a.pedro.note, keiSaysNo) { // the button was used
		a.pedro.note = ""
	}
}

// moved is told every event. A round ends with each of them, so also with every new
// item, phase, pause and undo, except those that leave the bidding open: a bid, the
// steps of the clock and the switches.
func (a *Auction) moved(ev auction.Event) {
	switch ev.Type {
	case auction.EvBid, auction.EvGoingOnce, auction.EvGoingTwice, auction.EvMute, auction.EvUnmute, auction.EvVoiceMode:
		return
	}
	a.newRound(ev.TimeMS)
}

func (a *Auction) asOf() asOf {
	return asOf{a.pedro.round.number, a.state.HighBid, a.state.HighBidder}
}

// heardAt is asOf for words that began a little while ago.
func (a *Auction) heardAt(startedMS int64) asOf {
	now := a.asOf()
	if startedMS < a.pedro.round.since {
		now.round = -1 // said about something that is over
	}
	return now
}

// outdated says whether an action comes too late: its round is over, or it would
// end or take back a bid that was not there when it was asked for.
func (a *Auction) outdated(asked asOf, c auction.Command) bool {
	now := a.asOf()
	if asked.round != now.round {
		return true
	}
	if asked == now {
		return false
	}
	events, err := a.decide(c)
	if err != nil {
		return false // the rules refuse it, with a better reason
	}
	after := a.state
	for _, ev := range events {
		after = auction.Apply(after, ev)
	}
	return after.HighBid < now.bid
}
