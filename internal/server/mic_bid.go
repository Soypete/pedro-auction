package server

import (
	"net/http"
	"strconv"

	"github.com/Soypete/pedro-auction/internal/auction"
)

// A ticket belongs to one detected phrase. Only the server timestamps it.
// It is transient: replay restores the last committed bid and pauses the clock.
type capture struct {
	ready            bool
	id               string
	at               int64
	amount, revision int
	automatic        bool
	asked            asOf // for commands; a name counts by revision and amount
}

const graceMS = 2500

func (a *Auction) asked() int {
	return max(a.mic.ask, auction.HostView(a.state, a.now()).MinBid)
}

func (a *Auction) setAsk(n int) error {
	if !a.bidPhase() || n < auction.HostView(a.state, a.now()).MinBid || n%5 != 0 {
		return &auction.APIError{Code: auction.CodeBadStep, Message: "Choose a live asking price in five dollar steps"}
	}
	if n != a.asked() {
		a.mic.revision++
		a.mic.ask = n
		a.mic.asks++
		a.remember()
		a.cutOff(a.now())
		a.host.send(a.hostJSON(), 0)
		a.room.send(a.roomJSON(), 0)
	}
	return nil
}

func (a *Auction) micChanged(ev auction.Event) {
	m := &a.mic
	switch ev.Type {
	case auction.EvSold, auction.EvSteal, auction.EvSettle, auction.EvSkip, auction.EvGift, auction.EvUnsold:
		m.readyAt = ev.TimeMS + 3000
	}
	switch ev.Type {
	case auction.EvStart, auction.EvBid, auction.EvUndo, auction.EvSkip, auction.EvSold, auction.EvUnsold:
		m.ask = 0
		if ev.Type == auction.EvStart {
			m.recent = nil
		}
	case auction.EvPause, auction.EvResume, auction.EvVoiceMode:
	default:
		return
	}
	m.revision++
	m.changed = ev.Seq
}

func (a *Auction) beginCapture(seq int) *capture {
	m := &a.mic
	now := a.now()
	ready := a.readyForVoice()
	if !a.listening() || (!ready && now >= a.state.DeadlineMS) || (ready && (now < m.readyAt || seq == 0)) || m.busy {
		return nil
	}
	m.serial++
	c := &capture{ready: ready, id: strconv.Itoa(m.serial), at: now, revision: m.revision, amount: a.asked(), asked: a.asOf(), automatic: !a.state.Manual && seq > 0 && seq >= m.changed && seq <= a.state.Seq}
	m.clip = c
	return c
}

func (a *Auction) hold(now int64) bool {
	s, c := &a.state, a.mic.clip
	if c == nil || c.ready || !c.automatic || !a.listening() || c.revision != a.mic.revision || now < s.DeadlineMS {
		return false
	}
	// The regular going calls do not sell anything. Keep the clock moving
	// through them. Only a sale or an unsold result may need to wait.
	if s.HighBidder != "" && s.Phase != auction.PhaseGoingTwice {
		return false
	}
	return now < s.DeadlineMS+graceMS && (a.mic.busy || now-c.at < 3500)
}

func (a *Auction) heard(c *capture, ids []string, w http.ResponseWriter) (string, error) {
	m := &a.mic
	now := a.now()
	if len(ids) == 0 {
		return "", nil
	}
	reason := "tied"
	if len(ids) == 1 {
		id := ids[0]
		if m.recent == nil {
			m.recent = map[string]int64{}
		}
		last, seen := m.recent[id]
		duplicate := seen && c.at-last < 1500
		if !duplicate {
			m.recent[id] = c.at
		}
		switch {
		case c.revision != m.revision || c.amount != a.asked() || now >= a.state.DeadlineMS+graceMS || (!c.automatic && !a.state.Manual):
			reason = "stale"
		case a.state.Manual:
			reason = "suggestion-only"
		case id == a.state.HighBidder:
			reason = "already-leading"
		case duplicate:
			reason = "duplicate"
		default:
			events, err := auction.Decide(a.state, auction.Command{Action: auction.ActBid, Amount: c.amount, Player: id}, now)
			if err == nil {
				events[0].Voice = true
				if err := a.commit(events); err != nil {
					return "not-saved", err
				}
				w.Header().Set("X-Voice-Bid", strconv.Itoa(c.amount))
				return "", nil
			}
			reason = "refused-by-rules"
		}
		if duplicate {
			return reason, nil
		}
	}
	m.id++
	a.host.heard(mustJSON(map[string]any{"id": m.id, "players": ids, "at_ms": now}))
	return reason, nil
}
