package banter

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Soypete/pedro-auction/internal/voice"
)

type PublicState struct {
	LotNumber     int
	LotName, Clue string
	Wrapped       bool
	Phase         string
}

type Source interface {
	Lines(ctx context.Context, s PublicState) ([]string, error)
}

type Config struct {
	Source           Source
	Cache            voice.Cache
	PlayerNames      []string
	Timeout, Backoff time.Duration
}

const capacity = 3

type clip struct{ key, path string }
type Pool struct {
	cfg     Config
	speech  *speech
	ctx     context.Context
	mu      sync.Mutex
	states  []PublicState
	secrets []string
	ready   map[int][]clip
	seen    map[string]bool
	wake    chan struct{}
	version uint64
	held    bool
	stop    context.CancelFunc
}

// New starts disabled. Cancel ctx to permanently stop the worker.
func New(ctx context.Context, cfg Config) *Pool {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 5 * time.Second
	}
	if cfg.Backoff <= 0 {
		cfg.Backoff = time.Second
	}
	cfg.PlayerNames = append([]string(nil), cfg.PlayerNames...)
	p := &Pool{cfg: cfg, ctx: ctx, seen: make(map[string]bool), wake: make(chan struct{}, 1)}
	if cfg.Cache.Generator != nil {
		p.speech = &speech{generator: cfg.Cache.Generator}
		p.cfg.Cache.Generator = p.speech
	}
	go p.run()
	return p
}

// Update enables preparation for current and optional next (zero means absent).
// Supply secret contents of every still-wrapped lot, never to Source.
func (p *Pool) Update(current, next PublicState, secrets []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var states []PublicState
	if current.LotNumber > 0 {
		states = append(states, current)
	}
	if next.LotNumber > 0 && next.LotNumber != current.LotNumber {
		states = append(states, next)
	}
	if slices.Equal(states, p.states) && slices.Equal(secrets, p.secrets) {
		return
	}
	if p.stop != nil {
		p.stop()
		p.stop = nil
	}
	p.version++
	p.states = states
	keep := make(map[int][]clip)
	for _, s := range states {
		private := privateWords(s, secrets)
		for _, old := range p.ready[s.LotNumber] {
			if Check(old.key, private, p.cfg.PlayerNames) == nil {
				keep[s.LotNumber] = append(keep[s.LotNumber], old)
			}
		}
	}
	p.ready = keep
	p.secrets = append([]string(nil), secrets...)
	p.signal()
}

func (p *Pool) Disable() { p.Update(PublicState{}, PublicState{}, nil) }

// Hold stops asking the model, and drops a request in flight, while somebody
// waits for the same model. Jokes that are ready stay.
func (p *Pool) Hold(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.held == on {
		return
	}
	p.held = on
	if !on {
		p.signal()
		return
	}
	if p.stop != nil {
		p.stop()
		p.stop = nil
	}
}

func (p *Pool) signal() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *Pool) Take(lot int) (string, bool) {
	if !p.mu.TryLock() {
		return "", false
	}
	defer p.mu.Unlock()
	q := p.ready[lot]
	if len(q) == 0 || p.ctx.Err() != nil {
		return "", false
	}
	p.ready[lot] = q[1:]
	p.signal()
	return q[0].path, true
}

func (p *Pool) run() {
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-p.wake:
		}
		p.mu.Lock()
		states, secrets, v := p.states, p.secrets, p.version
		p.mu.Unlock()
		for _, s := range states {
			p.mu.Lock()
			skip := p.held || v != p.version || len(p.ready[s.LotNumber]) >= capacity
			p.mu.Unlock()
			if skip || p.cfg.Source == nil || p.ctx.Err() != nil {
				continue
			}
			ok := p.fill(s, secrets, v)
			if p.speech != nil && p.speech.bad >= 2 {
				return
			}
			if !ok {
				p.mu.Lock()
				stale := v != p.version
				p.mu.Unlock()
				if stale {
					break
				}
				select {
				case <-p.ctx.Done():
					return
				case <-time.After(p.cfg.Backoff):
					p.signal()
				}
			}
		}
	}
}

type result struct {
	lines []string
	err   error
}

func (p *Pool) fill(s PublicState, secrets []string, v uint64) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	p.mu.Lock()
	if p.held || p.version != v || p.ctx.Err() != nil {
		p.mu.Unlock()
		return true
	}
	ctx, cancel := context.WithTimeout(p.ctx, p.cfg.Timeout)
	p.stop = cancel
	p.mu.Unlock()
	defer cancel()
	done := make(chan result, 1)
	go func() {
		var r result
		defer func() {
			if recover() != nil {
				r.err = errors.New("source panic")
			}
			done <- r
		}()
		r.lines, r.err = p.cfg.Source.Lines(ctx, s)
	}()
	var r result
	select {
	case <-ctx.Done():
		// Quarantine a non-cooperative source. Never launch a second
		// request while the first is stuck, even after a timeout.
		select {
		case <-p.ctx.Done():
		case <-done:
		}
		return false
	case r = <-done:
		if ctx.Err() != nil || r.err != nil {
			return false
		}
	}
	cancel()
	private := privateWords(s, secrets)
	for _, line := range r.lines[:min(24, len(r.lines))] {
		if Check(line, private, p.cfg.PlayerNames) != nil {
			continue
		}
		key := strings.Join(tokens(line), " ")
		p.mu.Lock()
		stop := p.version != v || len(p.ready[s.LotNumber]) >= capacity || p.ctx.Err() != nil
		p.mu.Unlock()
		if stop {
			return true
		}
		if p.seen[key] {
			continue
		}
		l := voice.Line{Text: line}
		if _, err := p.cfg.Cache.Ensure(l); err != nil {
			return false
		}
		path, exists := p.cfg.Cache.Path(l)
		if !exists {
			return false
		}
		p.mu.Lock()
		if p.version == v && p.ctx.Err() == nil {
			p.seen[key] = true
			p.ready[s.LotNumber] = append(p.ready[s.LotNumber], clip{key, path})
			ok = true

		}
		p.mu.Unlock()
	}
	return ok
}
