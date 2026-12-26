package server

import (
	"slices"
	"strings"

	"github.com/Soypete/pedro-auction/internal/auction"
)

// Pi needs seconds, and the auction does not wait. So everything he is asked is
// bound to the auction as it was then, and he may act only while it still is.

// asOf is the auction that a request was made for.
type asOf struct {
	round int // counts the changes that end every earlier request
	shows int // counts how often Pedro was told to run the auction, or to stop
	bid   int
	ask   int // the asked price
	// The switches of the phone.
	muted, byHand, jokes, quietFX bool
}

// mark is the auction from one time on.
type mark struct {
	at int64
	asOf
}

const marksKeptMS = 30000 // longer than any recording and its transcription

func (a *Auction) asOf() asOf {
	p := &a.pedro
	return asOf{p.round, p.shows, a.state.HighBid, a.asked(), a.state.Muted, a.state.Manual, a.live.on, a.effectsOff}
}

// newRound makes everything that was asked before too late.
func (a *Auction) newRound() {
	a.pedro.round++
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
	a.newRound()
}

// remember notes the auction as it is now, so that words can be bound to the moment
// they began. It is called after every change that asOf can see.
func (a *Auction) remember() {
	marks, now := a.pedro.marks, a.now()
	if m := a.asOf(); len(marks) == 0 || marks[len(marks)-1].asOf != m {
		marks = append(marks, mark{now, m})
	}
	for len(marks) > 1 && marks[1].at < now-marksKeptMS {
		marks = marks[1:]
	}
	a.pedro.marks = marks
}

// asOfTime is the auction as it was at a time. Before the first mark nobody knows,
// and then nothing may be done.
func (a *Auction) asOfTime(ms int64) asOf {
	for _, m := range slices.Backward(a.pedro.marks) {
		if m.at <= ms {
			return m.asOf
		}
	}
	return asOf{round: -1, shows: a.pedro.shows}
}

// outdated says whether an action comes too late: its round is over, somebody has
// used the same switch, or it would end or take back a bid that was not there when
// it was asked for.
func (a *Auction) outdated(asked asOf, c auction.Command) bool {
	now := a.asOf()
	switch {
	case asked.round != now.round:
		return true
	case c.Action == auction.ActMute, c.Action == auction.ActUnmute:
		return asked.muted != now.muted
	case c.Action == actVoiceBids:
		return asked.byHand != now.byHand
	case c.Action == actToggleBanter:
		return asked.jokes != now.jokes
	case c.Action == actToggleEffects:
		return asked.quietFX != now.quietFX
	case c.Action == actAsk:
		return asked.ask != now.ask
	case asked.bid == now.bid:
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
