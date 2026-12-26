package voice

import (
	"fmt"
	"path/filepath"

	"github.com/Soypete/pedro-auction/internal/auction"
)

// Message contains only cache URLs and playback instructions.
type Message struct {
	ID      int    `json:"id"`
	Group   string `json:"group"`
	Replace bool   `json:"replace"`
	// Moment is set for a line about how things stand now. The TV drops it, waiting or
	// playing, once the state has a later one. A call tells of an event and needs none.
	Moment int      `json:"moment,omitempty"`
	URLs   []string `json:"urls"`
	// Keys names the line behind each URL, so the TV can match an effect to it.
	Keys []string `json:"keys,omitempty"`
}

// Cue is copied at commit time. No prize contents or state snapshots are queued.
type Cue struct {
	Steal                       bool
	Seq, Lot, Amount, PerPerson int
	Kind, Player, Entered       string
	Welcome                     bool
}

// Announcer is owned by a single background worker.
type Announcer struct {
	cache    Cache
	lines    map[string]Line
	rotation map[string]int
}

func NewAnnouncer(dir string, lots []Lot, players []string) *Announcer {
	a := &Announcer{Cache{Dir: dir}, map[string]Line{}, map[string]int{}}
	for _, l := range AllLines(lots, players) {
		a.lines[l.Key] = l
	}
	return a
}

func (a *Announcer) variant(key string, n int) string {
	i := a.rotation[key]%n + 1
	a.rotation[key] = i
	return fmt.Sprintf("%s/%d", key, i)
}

func (a *Announcer) Messages(c Cue) []Message {
	var out []Message
	emit := func(group string, keys ...string) {
		m := Message{ID: c.Seq*16 + len(out), Group: group, Replace: group == "bid", URLs: []string{}}
		for _, key := range keys {
			if l, ok := a.lines[key]; ok {
				if p, ok := a.cache.Path(l); ok {
					m.URLs = append(m.URLs, "/audio/"+filepath.Base(p))
					m.Keys = append(m.Keys, key)
				}
			}
		}
		if len(m.URLs) > 0 {
			out = append(out, m)
		}
	}
	switch c.Kind {
	case "countdown":
		emit("countdown", fmt.Sprintf("countdown/%d", c.Amount))
	case auction.EvSteal:
		emit("steal", a.variant("steal_done", 3))
	case auction.EvStart:
		if c.Steal {
			emit("intro", a.variant("steal_intro", 3))
			break
		}
		if c.Welcome {
			emit("welcome", a.variant("welcome", 3))
			if len(out) > 0 {
				break
			}
		}
		emit("intro", fmt.Sprintf("intro/%d", c.Lot))
	case auction.EvBid:
		emit("bid", "name/"+c.Player, fmt.Sprintf("bid/%d", c.Amount))
	case auction.EvGoingOnce, auction.EvGoingTwice:
		emit("call", a.variant(c.Kind, 4))
	case auction.EvSold:
		emit("sold", a.variant("sold/"+c.Player, 2))
		if len(out) == 0 {
			emit("sold", a.variant("sold", 3))
		}
	case auction.EvUnsold:
		if !c.Steal && c.Entered != auction.PhaseGift {
			emit("other", a.variant("unsold", 3))
		}
	case auction.EvGift:
		emit("other", a.variant("gift", 3))
	}
	switch c.Entered {
	case auction.PhaseGift:
		emit("other", a.variant("gift", 3))
	case auction.PhasePayout:
		if c.PerPerson == 0 {
			emit("payout", a.variant("pot_growing", 3))
		} else {
			emit("payout", fmt.Sprintf("payout/%d", c.PerPerson))
		}
	case auction.PhaseMakingChange:
		emit("other", a.variant("making_change", 3))
	case auction.PhaseTrade:
		emit("other", a.variant("trade", 3), a.variant("finale", 3))
	}
	return out
}
