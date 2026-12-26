package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"regexp"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/voice"
)

// EnableVoice is called once at startup, before serving requests.
func (a *Auction) playerNames() []string {
	var names []string
	for _, p := range a.state.Players {
		names = append(names, p.Name)
	}
	return names
}

func (a *Auction) EnableVoice(ctx context.Context, dir string) {
	if dir == "" {
		return
	}
	a.voiceDir = dir
	a.cues = make(chan voice.Cue, 16)
	var lots []voice.Lot
	for _, p := range a.state.Prizes {
		lots = append(lots, voice.Lot{Number: p.Lot, Name: p.Name, Wrapped: p.Wrapped, Clue: p.Clue})
	}
	ann := voice.NewAnnouncer(dir, lots, a.playerNames())
	a.initPrompts(ann.Prompts())
	for i := 1; i <= 5; i++ {
		if m := ann.Messages(voice.Cue{Kind: "countdown", Amount: i}); len(m) > 0 {
			a.countdown[i] = m[0].URLs[0]
		}
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case cue := <-a.cues:
				for _, m := range ann.Messages(cue) {
					a.room.speak(cue.Seq, mustJSON(m))
				}
			}
		}
	}()
}

func (a *Auction) announce(ev auction.Event, previous string) {
	if ev.Type == auction.EvStart || ev.Type == auction.EvBid {
		a.lastNumber = 0
	}
	first := ev.Type == auction.EvStart && !a.started
	a.started = a.started || ev.Type == auction.EvStart
	if a.mic.status == "on" && (ev.Type == auction.EvGoingOnce || ev.Type == auction.EvGoingTwice) {
		return
	}
	if a.cues == nil || a.state.Muted {
		return
	}
	if ev.Type == auction.EvUndo {
		// A stop bypasses the lookup queue, even when that queue is full.
		a.room.speak(ev.Seq, mustJSON(voice.Message{ID: ev.Seq * 16, Group: "other", Replace: true, URLs: []string{}}))
		return
	}
	if a.introduces(ev) {
		return
	}
	a.cue(ev, previous, first)
}

// cue queues the app's own clips for an event.
func (a *Auction) cue(ev auction.Event, previous string, first bool) {
	c := voice.Cue{Steal: ev.Steal != 0 || (ev.Type == auction.EvUnsold && ev.Lot == 0), Seq: ev.Seq, Kind: ev.Type, Player: ev.Player, Amount: ev.Amount, Lot: ev.Lot, Welcome: first}
	if previous != a.state.Phase {
		c.Entered = a.state.Phase
	}
	if a.state.Payout != nil {
		c.PerPerson = a.state.Payout.PerPerson
	}
	select {
	case a.cues <- c:
	default:
	}
}

var audioName = regexp.MustCompile("^[0-9a-fA-F]{64}[.]wav$")

func (a *Auction) audio(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if a.voiceDir == "" || !audioName.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(a.voiceDir, name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	f, err := os.OpenInRoot(a.voiceDir, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "audio/wav")
	http.ServeContent(w, r, name, info.ModTime(), f)
}

// spokenMoment numbers what is true now, for the lines about it. It rises with every
// event and every new asked price.
func (a *Auction) spokenMoment() int { return a.state.Seq + a.mic.asks }

// Timed clips use slots after committed calls and before the next event.
// A room that joined during this state can hear new ticks, never old ones.
func (a *Auction) timed(group, url string, slot int) {
	seq := a.state.Seq
	a.room.speak(seq+1, mustJSON(voice.Message{ID: seq*16 + slot, Group: group, Replace: true, Moment: a.spokenMoment(), URLs: []string{url}}))
}

func (a *Auction) count(now int64) {
	s := &a.state
	left := s.DeadlineMS - now
	if a.mic.status == "on" || s.Phase != auction.PhaseBidding || s.Paused || s.Muted || left <= 0 || left > 5000 {
		return
	}
	n := int((left + 999) / 1000)
	if n == a.lastNumber {
		return
	}
	a.lastNumber = n
	if url := a.countdown[n]; url != "" {
		a.timed("countdown", url, 12-n)
	}
}
