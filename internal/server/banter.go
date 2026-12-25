package server

import (
	"context"
	"path/filepath"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/banter"
	"github.com/Soypete/pedro-auction/internal/voice"
)

type livePool interface {
	Update(banter.PublicState, banter.PublicState, []string)
	Disable()
	Hold(bool)
	Take(int) (string, bool)
}

type commentary struct {
	pool   livePool
	on     bool
	last   int64
	played map[int]int
}

// EnableBanter is startup-only. Without an endpoint or a voice the toggle stays off.
func (a *Auction) EnableBanter(ctx context.Context, model banter.Model) {
	if model.URL == "" || a.voiceDir == "" || a.tts == nil {
		return
	}
	var names []string
	for _, p := range a.state.Players {
		names = append(names, p.Name)
	}
	pool := banter.New(ctx, banter.Config{Source: model, Timeout: banter.ModelTimeout, PlayerNames: names,
		Cache: voice.Cache{Dir: a.voiceDir, Generator: a.tts}})
	a.live = commentary{pool: pool, on: true, last: a.now(), played: make(map[int]int)}
	a.updateBanter()
}

// holdBanter keeps the jokes off the model while Pedro thinks: they share it.
func (a *Auction) holdBanter(on bool) {
	if a.live.pool != nil {
		a.live.pool.Hold(on)
	}
}

func (a *Auction) toggleBanter() {
	if a.live.pool == nil {
		return
	}
	a.live.on = !a.live.on
	a.live.last = a.now()
	a.updateBanter()
	a.host.send(a.hostJSON(), 0)
	// An unchanged room snapshot interrupts optional speech without exposing
	// host settings or consuming an auction event number.
	a.room.send(a.roomJSON(), 0)
}

func (a *Auction) updateBanter() {
	b := &a.live
	if b.pool == nil {
		return
	}
	if !b.on || a.state.Steal != 0 {
		b.pool.Disable()
		return
	}
	s := &a.state
	sold := make(map[int]bool)
	for _, w := range s.Winners {
		sold[w.Lot] = true
	}
	var secrets []string
	var current, next banter.PublicState
	for _, p := range s.Prizes {
		if p.Wrapped && !sold[p.Lot] {
			secrets = append(secrets, p.SecretContents)
		}
		public := banter.PublicState{LotNumber: p.Lot, LotName: p.Name, Wrapped: p.Wrapped, Clue: p.Clue, Phase: s.Phase}
		if p.Lot == s.CurrentLot {
			current = public
		}
		if len(s.Queue) > 0 && p.Lot == s.Queue[0] {
			public.Phase = auction.PhaseReady
			next = public
		}
	}
	b.pool.Update(current, next, secrets)
}

func (a *Auction) tryBanter(now int64) {
	b, s := &a.live, &a.state
	lot := s.CurrentLot
	if !b.on || s.Steal != 0 || s.Phase != auction.PhaseBidding || s.Muted || s.Paused || lot == 0 ||
		b.played[lot] >= 2 || now-b.last < 6000 || s.DeadlineMS-now < 14000 {
		return
	}
	path, ok := b.pool.Take(lot)
	if !ok {
		return
	}
	b.played[lot]++
	b.last = now
	a.timed("banter", "/audio/"+filepath.Base(path), 3+b.played[lot])
}
