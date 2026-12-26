// Package server runs one auction over HTTP: it owns the live state, the event
// log and the clock, and streams the state to the host page and the TV page.
package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/listen"
	"github.com/Soypete/pedro-auction/internal/voice"
)

// EventLog stores events durably. Append returns only once they are on disk.
type EventLog interface {
	Append(events ...auction.Event) error
}

// Auction is the single owner of the auction state. Every change goes through
// commit: logged first, then applied, then broadcast, then acknowledged.
type Auction struct {
	buildID    string
	prompts    reminders
	mic        microphone
	live       commentary
	pedro      pedro
	show       show
	tts        voice.Generator // for Pedro's answers
	roster     *listen.Roster  // set once, before serving
	countdown  [6]string
	lastNumber int
	now        func() int64 // milliseconds since the Unix epoch
	log        EventLog

	mu         sync.Mutex
	state      auction.State
	host       *broadcaster
	room       *broadcaster
	started    bool
	effectsOff bool
	voiceDir   string
	cues       chan voice.Cue
}

// Setup is what a new auction starts with. A log that already has events keeps
// the players and prizes it began with, whatever the files say now.
type Setup struct {
	Players []auction.Guest
	Prizes  []auction.Prize
	Steals  []int           // after these completed item counts
	Voice   voice.Generator // makes the clips of jokes and Pedro's answers; nil makes none
}

// New rebuilds the auction from the events already in the log. An empty history
// starts a new auction from setup. A lot that was live when the last
// run stopped comes back paused.
func New(log EventLog, history []auction.Event, setup Setup, now func() int64) (*Auction, error) {
	a := &Auction{mic: microphone{status: "off"}, now: now, log: log, state: auction.NewState(), tts: setup.Voice, host: newBroadcaster(), room: newBroadcaster()}
	if len(history) == 0 {
		opening := auction.Event{Seq: 1, TimeMS: now(), Type: auction.EvInit, Players: setup.Players, Prizes: setup.Prizes, Steals: setup.Steals}
		if err := a.seat(auction.Seat(setup.Players)); err != nil {
			return nil, err
		}
		return a, a.commit([]auction.Event{opening})
	}
	if history[0].Type != auction.EvInit {
		return nil, fmt.Errorf("event log starts with %q, want %q", history[0].Type, auction.EvInit)
	}
	for i, ev := range history {
		if ev.Seq != i+1 {
			return nil, fmt.Errorf("event log line %d has seq %d", i+1, ev.Seq)
		}
		a.started = a.started || ev.Type == auction.EvStart
		a.state = auction.Apply(a.state, ev)
		a.micChanged(ev)
	}
	if err := a.seat(a.state.Players); err != nil {
		return nil, err
	}
	a.remember()
	return a, a.commit(auction.Restart(a.state, now()))
}

// CheckNames says whether the microphone can tell these people apart from the
// other words it knows.
func CheckNames(guests []auction.Guest) error {
	_, err := listen.NewRoster(auction.Seat(guests))
	return err
}

// seat tells the microphone who is playing.
func (a *Auction) seat(players []auction.Player) error {
	if len(players) == 0 {
		return errors.New("the auction has no players")
	}
	roster, err := listen.NewRoster(players)
	a.roster = roster
	return err
}

// Do carries out one host action. It returns an *auction.APIError when the rules
// refuse it; any other error means the action could not be saved. Either way
// nothing changed.
func (a *Auction) Do(c auction.Command) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.do(c)
}

const (
	actAsk           = "ask"
	actVoiceBids     = "toggle_voice_bids"
	actToggleBanter  = "toggle_banter"
	actToggleEffects = "toggle_effects"
)

// do is Do for a caller that holds mu.
func (a *Auction) do(c auction.Command) error {
	a.cancelPrompt()
	if c.Action == actAsk {
		return a.setAsk(c.Amount)
	}
	if c.Action == actToggleBanter {
		a.toggleBanter()
		return nil
	}
	if c.Action == actToggleEffects {
		// Not saved: a restart turns the TV's sound effects back on.
		a.effectsOff = !a.effectsOff
		a.remember()
		a.host.send(a.hostJSON(), 0)
		a.room.send(a.roomJSON(), a.state.Seq-1)
		return nil
	}
	events, err := a.decide(c)
	if err != nil {
		return err
	}
	return a.commit(events)
}

// decide returns the events of an action without carrying it out. The asked price
// and the switches for jokes and effects have none: they are not in the log.
func (a *Auction) decide(c auction.Command) ([]auction.Event, error) {
	switch c.Action {
	case actVoiceBids:
		return []auction.Event{{Type: auction.EvVoiceMode, Seq: a.state.Seq + 1, TimeMS: a.now(), Manual: !a.state.Manual}}, nil
	case actAsk, actToggleBanter, actToggleEffects:
		return nil, nil
	}
	return auction.Decide(a.state, c, a.now())
}

// Tick moves the clock on: going once, going twice, sold, or no bids.
func (a *Auction) Tick() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	a.tickMic(now)
	if a.hold(now) {
		return nil
	}
	if err := a.commit(auction.Tick(a.state, now)); err != nil {
		return err
	}
	a.count(now)
	if a.pedro.window == nil {
		a.tryBanter(now)
	}
	a.tickPedro(now)
	a.tickShow(now)
	if a.pedro.window == nil {
		a.prompt(now)
	}
	return nil
}

// Run calls Tick at every interval until stop is closed. A tick that cannot be
// saved is reported and tried again at the next one.
func (a *Auction) Run(stop <-chan struct{}, interval time.Duration, report func(error)) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			if err := a.Tick(); err != nil {
				report(fmt.Errorf("clock: %w", err))
			}
		}
	}
}

// commit is the only place the state changes after startup. The caller holds mu.
func (a *Auction) commit(events []auction.Event) error {
	if len(events) == 0 {
		return nil
	}
	if err := a.log.Append(events...); err != nil {
		return fmt.Errorf("save event: %w", err)
	}
	for _, ev := range events {
		previous := a.state.Phase
		a.state = auction.Apply(a.state, ev)
		a.moved(ev)
		a.micChanged(ev)
		a.remember()
		a.dropStaleCard()
		a.showEvent(ev)
		a.host.send(a.hostJSON(), 0)
		// Discard older lookups even when this event has no clip.
		a.room.send(a.roomJSON(), ev.Seq-1)
		a.announce(ev, previous)
		a.schedulePrompt(previous, ev)
		a.live.last = ev.TimeMS
		a.updateBanter()
	}
	return nil
}

func (a *Auction) hostJSON() []byte {
	return mustJSON(struct {
		auction.Host
		VoiceBids   bool       `json:"voice_bids"`
		VoiceLeader bool       `json:"voice_leader"`
		Asked       int        `json:"asked"`
		EventSeq    int        `json:"event_seq"`
		Mic         string     `json:"mic"`
		BanterOn    bool       `json:"banter_on"`
		EffectsOn   bool       `json:"effects_on"`
		Pedro       *pedroView `json:"pedro"`
	}{auction.HostView(a.state, a.now()), !a.state.Manual, a.state.VoiceLeader, a.asked(), a.state.Seq, a.mic.status, a.live.on, !a.effectsOff, a.pedroView()})
}

// roomJSON is all the TV page ever gets. It is built from RoomView only.
func (a *Auction) roomJSON() []byte {
	return mustJSON(struct {
		auction.Room
		Asked      int    `json:"asked"`
		BuildID    string `json:"build_id"`
		VoiceReady bool   `json:"voice_ready"`
		WaitMS     int64  `json:"voice_wait_ms"`
		EventSeq   int    `json:"event_seq"`
		Moment     int    `json:"moment"`
		EffectsOff bool   `json:"sfx_off,omitempty"`
	}{auction.RoomView(a.state, a.now()), a.asked(), a.buildID, a.readyForVoice(), max(0, a.mic.readyAt-a.now()), a.state.Seq, a.spokenMoment(), a.effectsOff})
}

func (a *Auction) subscribeHost() *subscriber { return a.subscribe(a.host, a.hostJSON) }
func (a *Auction) subscribeRoom() *subscriber { return a.subscribe(a.room, a.roomJSON) }

// subscribe joins b with the current state as the first message, so no change
// can fall between the two.
func (a *Auction) subscribe(b *broadcaster, current func() []byte) *subscriber {
	a.mu.Lock()
	defer a.mu.Unlock()
	return b.subscribe(current(), a.state.Seq)
}

// mustJSON marshals a view. Views are plain structs, so this cannot fail.
func mustJSON(v any) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}
