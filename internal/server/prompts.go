package server

import (
	"github.com/Soypete/pedro-auction/internal/auction"
)

// Scheduled prompts never enter the voice lookup queue. Each tick either
// uses an already verified URL or stays silent.
type reminders struct {
	clips     map[string][]string
	rotation  map[string]int
	asked     map[int]bool
	group     string
	due, last int64
	sent      int
	paid      bool
}

func (a *Auction) initPrompts(clips map[string][]string) {
	a.prompts = reminders{clips: clips, rotation: map[string]int{}, asked: map[int]bool{}}
	a.schedulePrompt("", auction.Event{TimeMS: a.now()})
}

func (a *Auction) schedulePrompt(previous string, ev auction.Event) {
	p, s := &a.prompts, &a.state
	if p.clips == nil {
		return
	}
	if previous == s.Phase && ev.Type != auction.EvUndo {
		return
	}
	p.group, p.due, p.sent = "", 0, 0
	delay := int64(4000)
	switch s.Phase {
	case auction.PhaseReady:
		p.paid = false
		if len(s.Queue) == 0 {
			return
		}
		p.group = "next"
		if !a.started {
			p.group = "first"
		}
		if auction.HostView(*s, ev.TimeMS).StealNext {
			p.group = "steal"
		}
		// The TV celebrates a win for 3.5 s and a steal for 5 s.
		switch ev.Type {
		case auction.EvSold, auction.EvSettle, auction.EvGift:
			delay += 3500
		case auction.EvSteal:
			delay += 5000
		}
	case auction.PhaseBidding:
		if s.HighBid != 0 || s.CurrentLot == 0 || p.asked[s.CurrentLot] {
			return
		}
		p.group = "name"
		delay = 8000
	case auction.PhasePayout, auction.PhaseMakingChange:
		if p.paid {
			return
		}
		p.group = "payout"
		delay = 7500
	default:
		return
	}
	p.due = ev.TimeMS + delay
}

// Completed audio can outlast the TV animation. Leave room for reactions.
func (a *Auction) quiet(seq int) {
	p := &a.prompts
	if seq == a.state.Seq && p.due != 0 && p.group != "name" {
		p.due = max(p.due, a.now()+4000)
	}
}

func (a *Auction) cancelPrompt() {
	p := &a.prompts
	if p.last != 0 && a.now()-p.last < 3000 {
		a.room.send(a.roomJSON(), 0)
		p.last = 0
	}
}

func (a *Auction) prompt(now int64) {
	p, s, m := &a.prompts, &a.state, &a.mic
	if p.due == 0 || now < p.due || s.Paused || s.Muted || s.Manual || m.status != "on" || m.busy || m.clip != nil && now-m.clip.at < 3500 {
		return
	}
	urls := p.clips[p.group]
	if len(urls) == 0 {
		return
	}
	switch p.group {
	case "next", "steal":
		if a.showOn() {
			return // Pedro opens the next one; nobody has to say it
		}
	}
	switch p.group {
	case "name":
		if s.Phase != auction.PhaseBidding || s.HighBid != 0 || s.DeadlineMS-now <= 10000 {
			return
		}
		p.asked[s.CurrentLot] = true
		p.due = 0
	case "payout":
		p.paid = true
		p.due = 0
	default:
		p.due = now + 60000
		if p.sent == 0 {
			p.due = now + 30000
		}
	}
	i := p.rotation[p.group]
	p.rotation[p.group]++
	p.sent++
	p.last = now
	a.timed("prompt", urls[i%len(urls)], 3)
}
