package auction

import (
	"fmt"
	"strconv"
	"strings"
)

type StealRound struct {
	Number int `json:"number"`
	Total  int `json:"total"`
}

type StealOption struct {
	Lot    int    `json:"lot"`
	Name   string `json:"name"`
	Player string `json:"player"`
}

// Before bidding there is no bidder to exclude.
func (s *State) options(exclude string) []StealOption {
	out := []StealOption{}
	for _, w := range s.Winners {
		if w.StolenFrom == "" && w.Player != exclude {
			out = append(out, StealOption{w.Lot, w.Name, w.Player})
		}
	}
	return out
}

func (s *State) nextSteal() int {
	if s.Phase != PhaseReady || len(s.Queue) == 0 {
		return 0
	}
	for i, after := range s.Steals {
		if i+1 > s.LastSteal && after == len(s.Winners) && len(s.options("")) > 0 {
			return i + 1
		}
	}
	return 0
}

func (s *State) applySteal(ev Event) {
	for i := range s.Winners {
		w := &s.Winners[i]
		if w.Lot == ev.Lot {
			s.player(ev.Player).Balance -= ev.Price
			s.player(ev.From).Balance += ev.Price
			w.StolenFrom, w.StolenFor, w.Player = ev.From, ev.Price, ev.Player
			s.endSteal()
			return
		}
	}
}

func (s *State) endSteal() {
	s.clearLot()
	s.Steal = 0
	s.Phase = PhaseReady
}

// ParseSteals accepts increasing completed-item counts, leaving at least
// one regular item after the final steal.
func ParseSteals(raw string) ([]int, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var counts []int
	last := 0
	for _, part := range strings.Split(raw, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n <= last || n >= 29 {
			return nil, fmt.Errorf("-steals must be empty or increasing item counts from 1 to 28, got %q", raw)
		}
		counts = append(counts, n)
		last = n
	}
	return counts, nil
}
