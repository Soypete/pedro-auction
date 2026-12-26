package server

import (
	"net/http"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/listen"
)

func (a *Auction) readyForVoice() bool {
	s := &a.state
	return s.Phase == auction.PhaseReady && !s.Paused && !s.Manual && s.Payout == nil && len(s.Queue) > 0
}

func (a *Auction) spokenStart(c *capture, text string, w http.ResponseWriter) error {
	if !c.automatic || c.revision != a.mic.revision || !a.readyForVoice() || c.at < a.mic.readyAt {
		return nil
	}
	next := a.state.Queue[0]
	ok, hint := listen.Start(text, next, auction.HostView(a.state, a.now()).StealNext)
	if hint {
		w.Header().Set("X-Mic-Hint", "Say start steal, or use the phone")
	}
	start := auction.Command{Action: auction.ActStart}
	if !ok || a.outdated(c.asked, start) {
		return nil
	}
	events, err := auction.Decide(a.state, start, a.now())
	if err != nil {
		return err
	}
	events[0].Voice = true
	return a.commit(events)
}
