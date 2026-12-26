package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/listen"
	"github.com/Soypete/pedro-auction/internal/pilot"
)

const (
	clipCutMS     = 2900  // a clip this long was cut at the fast lane's limit
	askWindowMS   = 10000 // how long the mic waits for a request after a tap
	bidsFirstMS   = 10000 // this close to a sale the mic belongs to the bidders
	cardLifeMS    = 60000
	mostActions   = 4 // in one request
	mostAskLetter = 300
)

const (
	codeNotNow   = "not_now"
	codeNeedsTap = "needs_tap"
	codeNotSaid  = "not_said"
)

// agent is Pi, seen from the auction.
type agent interface {
	Ready() bool
	Owns(token string) bool
	Ask(ctx context.Context, text string) (string, error)
}

// pedro is the slow lane: one request at a time, from the phone or the mic, for
// Pi. All fields are protected by Auction.mu, which is never held while Pi works.
type pedro struct {
	started bool // Pi has been ready at least once
	agent   agent
	reports map[string]string // CSV file by report name
	ctx     context.Context

	window  *askWindow
	wakeOff bool // the phone's Wake word switch
	told    roomPedro
	request *request
	ready   bool // as last told to the phone
	card    *card
	lastID  int
	note    string // what the phone shows: a problem or a hint
	heard   string
	answer  string
	private bool // the answer is for the phone only

	speech speech
}

// askWindow is the time in which the next phrase belongs to Pedro.
type askWindow struct {
	fromMS, untilMS int64
	speaking        bool   // the auctioneer is talking, so the time has not started
	prefix          string // the start of a request that was cut off
	over            bool   // time is up; only a phrase that began before may still come
}

// request is what Pi is working on, and how much it may still do.
type request struct {
	text    string
	actions int
	undone  bool
	outcome string // what the last action did, for the phone
	stopped bool   // refused, or waiting for a tap: nothing more this time
	private bool   // Pi saw money that only the host may see
}

// card is one action that waits for the host's tap.
type card struct {
	id      int
	text    string
	command auction.Command
	about   string // the situation it was made in
	untilMS int64
}

// EnablePedro is startup-only. Without it the phone shows no Ask Pedro.
func (a *Auction) EnablePedro(ctx context.Context, pi agent, reports map[string]string) {
	a.pedro = pedro{agent: pi, ctx: ctx, reports: reports}
}

// pedroView is the phone's part of the state. The heard words go no further.
type pedroView struct {
	Ready     bool      `json:"ready"`
	Listening bool      `json:"listening"`
	WakeWord  bool      `json:"wake_word"`
	Thinking  bool      `json:"thinking"`
	Note      string    `json:"note"`
	Heard     string    `json:"heard"`
	Answer    string    `json:"answer"`
	Private   bool      `json:"private"` // shown, never spoken
	Card      *cardView `json:"card"`
}

type cardView struct {
	ID   int    `json:"id"`
	Text string `json:"text"`
}

func (a *Auction) pedroView() *pedroView {
	p := &a.pedro
	if p.agent == nil || !p.started && !p.agent.Ready() {
		return nil // the phone shows no Pedro until he has started once
	}
	v := &pedroView{Ready: p.agent.Ready(), Listening: p.window != nil && !p.window.over, WakeWord: !p.wakeOff, Thinking: p.request != nil, Note: p.note, Heard: p.heard, Answer: p.answer, Private: p.private}
	if p.card != nil {
		v.Card = &cardView{p.card.id, p.card.text}
	}
	return v
}

// roomPedro is what the TV page may know: its mic then takes a longer phrase in
// any phase, and PedroBot reacts.
type roomPedro struct {
	Listening bool `json:"listening"`
	Thinking  bool `json:"thinking"`
}

// tellPedro tells the phone, and the TV page if it matters there.
func (a *Auction) tellPedro() {
	p := &a.pedro
	if now := (roomPedro{p.window != nil, p.request != nil}); now != p.told {
		p.told = now
		a.room.event("pedro", mustJSON(now))
	}
	a.host.send(a.hostJSON(), 0)
}

// saleSoon says whether a sale is so close that the mic must stay with bids.
func (a *Auction) saleSoon(now int64) bool {
	s := &a.state
	switch s.Phase {
	case auction.PhaseGoingOnce, auction.PhaseGoingTwice:
		return !s.Paused
	case auction.PhaseBidding:
		return !s.Paused && s.DeadlineMS-now < bidsFirstMS
	}
	return false
}

func notNow(message string) error { return &auction.APIError{Code: codeNotNow, Message: message} }

// OpenPedro opens the listening window.
func (a *Auction) OpenPedro() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.pedroFree(); err != nil {
		return err
	}
	now := a.now()
	if a.mic.client == nil || a.mic.status != "on" {
		return notNow("The TV microphone is off. Type your question instead")
	}
	if a.saleSoon(now) {
		return notNow("Try again after this item")
	}
	a.clearPedro()
	a.pedro.window = &askWindow{fromMS: now, untilMS: now + askWindowMS}
	a.tellPedro()
	return nil
}

// ClosePedro cancels the window.
func (a *Auction) ClosePedro() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pedro.window = nil
	a.tellPedro()
}

// AskPedro takes a typed request.
func (a *Auction) AskPedro(text string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.pedroFree(); err != nil {
		return err
	}
	if strings.TrimSpace(text) == "" || len(text) > mostAskLetter {
		return notNow("Type a short question first")
	}
	a.pedro.window = nil
	a.startPedro(text)
	return nil
}

func (a *Auction) pedroFree() error {
	switch p := &a.pedro; {
	case p.agent == nil || !p.agent.Ready():
		return notNow("Pedro is not available. Use the buttons")
	case p.request != nil:
		return notNow("Pedro is still busy")
	}
	return nil
}

func (a *Auction) clearPedro() {
	p := &a.pedro
	p.note, p.heard, p.answer, p.private, p.card = "", "", "", false, nil
	p.speech.drop()
}

// SlowLane is the mic's way to Pedro. It is called with every transcript, before
// names and commands are looked for, and says whether the clip was for Pedro. It
// returns at once. Only two things are: the first phrase that began after a tap on
// Ask Pedro, and a phrase that starts with his name.
func (a *Auction) SlowLane(text string, startedMS, clipMS int64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pedro.agent == nil {
		return false
	}
	if w := a.pedro.window; w != nil && !w.speaking && startedMS >= w.fromMS && startedMS <= w.untilMS {
		if strings.TrimSpace(text) == "" {
			return true // a noise; the window stays open
		}
		a.pedro.window = nil
		if err := a.pedroFree(); err != nil {
			a.pedro.note = err.Error()
			a.tellPedro()
		} else {
			a.startPedro(strings.TrimSpace(w.prefix + " " + text))
		}
		return true
	}
	alone, ok := listen.Wake(text)
	if !ok || a.pedro.wakeOff {
		return false
	}
	now := a.now()
	err := a.pedroFree()
	if err == nil && a.saleSoon(now) {
		err = notNow("Try again after this item")
	}
	switch {
	case err != nil:
		if a.pedro.request == nil {
			a.pedro.note = err.Error()
		}
		a.tellPedro()
	case alone, clipMS >= clipCutMS:
		// Never act on half a request: wait for the rest.
		a.clearPedro()
		a.pedro.window = &askWindow{fromMS: now, untilMS: now + askWindowMS}
		if !alone {
			a.pedro.window.prefix, a.pedro.heard = text, text
		}
		a.tellPedro()
	default:
		a.startPedro(text)
	}
	return true
}

// SetWakeWord turns the name on or off. The button always works.
func (a *Auction) SetWakeWord(on bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pedro.wakeOff = !on
	a.tellPedro()
}

// Speaking is told by the TV page when the auctioneer starts and stops talking.
// The ten seconds count from the end of the clip.
func (a *Auction) Speaking(on bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if w := a.pedro.window; w != nil && !w.over && w.speaking != on {
		now := a.now()
		w.speaking, w.fromMS, w.untilMS = on, now, now+askWindowMS
	}
}

// startPedro hands the request over. The caller holds mu.
func (a *Auction) startPedro(text string) {
	a.clearPedro()
	req := &request{text: text}
	a.pedro.request, a.pedro.heard = req, text
	a.holdBanter(true)
	a.tellPedro()
	pi, ctx := a.pedro.agent, a.pedro.ctx
	go func() {
		answer, err := pi.Ask(ctx, text)
		a.mu.Lock()
		defer a.mu.Unlock()
		a.finishPedro(req, answer, err)
	}()
}

func (a *Auction) finishPedro(req *request, answer string, err error) {
	p := &a.pedro
	p.request = nil
	a.holdBanter(false)
	answer = oneLine(answer)
	switch {
	case errors.Is(err, pilot.ErrSlow):
		p.note = "Pedro took too long. Check the screen, then use the buttons"
	case err != nil:
		p.note = "Pedro is not answering. Use the buttons"
	case a.tellsSecret(answer):
		p.note = "Pedro's answer had a surprise in it, so it is not shown"
	case answer == "":
		// Pi stops after an action. The auctioneer calls it, so nothing is said twice.
		p.answer = req.outcome
	case req.actions == 0 && claim.MatchString(strings.ReplaceAll(answer, "’", "'")):
		p.note = "Pedro did not do it. Ask again or use the buttons"
	default:
		p.answer, p.private = answer, req.private || !speakable(answer) || !speakable(req.text)
		if !p.private {
			a.prepareSpeech(answer)
		}
	}
	a.tellPedro()
}

// tickPedro closes a window that ran out or that a sale has overtaken, and an
// old card.
func (a *Auction) tickPedro(now int64) {
	p := &a.pedro
	if p.agent == nil {
		return
	}
	ready := p.agent.Ready()
	changed := ready != p.ready
	p.ready = ready
	p.started = p.started || ready
	if w := p.window; w != nil {
		switch {
		case a.saleSoon(now):
			p.note = "Try again after this item"
			a.pedro.window = nil
			changed = true
		case w.speaking && now > w.fromMS+longestClipMS, w.over && now > w.untilMS+clipGraceMS:
			a.pedro.window = nil
			changed = true
		case !w.speaking && !w.over && now > w.untilMS:
			w.over = true
			p.note = "Time is up. Tap again or type"
			changed = true
		}
	}
	if p.card != nil && now > p.card.untilMS {
		p.card = nil
		changed = true
	}
	if changed {
		a.tellPedro()
	}
	a.trySpeech(now)
}

// clipGraceMS lets a phrase that began in time be finished and transcribed.
const clipGraceMS = 9000

// longestClipMS is when to stop believing that the auctioneer still talks.
const longestClipMS = 25000

// needsYes says whether an action has to wait for the host. It tries the action on
// a copy and compares the money and the prizes, so it holds for every action there
// is or will be, undo included.
func (a *Auction) needsYes(c auction.Command) (bool, error) {
	events, err := a.decide(c)
	if err != nil {
		return false, err
	}
	after := a.state
	for _, ev := range events {
		after = auction.Apply(after, ev)
	}
	return c.Override || !auction.SameMoney(a.state, after), nil
}

// PedroDo carries out an action that Pi asked for, or turns it into a card for
// the host's tap. This is the only way Pi can act, whatever its prompt says.
func (a *Auction) PedroDo(token string, c auction.Command) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	p := &a.pedro
	req := p.request
	if p.agent == nil || !p.agent.Owns(token) {
		return notNow("This Pi can only look. Use the host page, or Ask Pedro there")
	}
	if req == nil {
		return notNow("No request is open")
	}
	if req.stopped || req.actions >= mostActions {
		return notNow("Nothing more in this request. Tell the host")
	}
	req.actions++
	err := a.pedroDo(req, c)
	if err == nil {
		req.outcome = "Done: " + a.describe(c)
	} else {
		req.stopped, req.outcome = true, err.Error()
		if p.card != nil {
			req.outcome = "" // the card says it
		}
		var rule *auction.APIError
		if errors.As(err, &rule) && (rule.Code == auction.CodeOverBalance || rule.Code == auction.CodeNotEnoughCash) {
			req.private = true
		}
	}
	return err
}

func (a *Auction) pedroDo(req *request, c auction.Command) error {
	if c.Action == auction.ActBid {
		players, dollars := a.roster.Spoken(req.text)
		if !slices.Contains(players, c.Player) || !slices.Contains(dollars, c.Amount) {
			return &auction.APIError{Code: codeNotSaid, Message: "That name and amount were not both said. Ask for them"}
		}
	}
	if c.Action == auction.ActUndo {
		if req.undone {
			return notNow("Only one undo in one request")
		}
		req.undone = true
	}
	// What the rules would refuse after the tap is refused now.
	if wait, err := a.needsYes(c); err != nil {
		return err
	} else if !wait {
		return a.do(c)
	}
	p := &a.pedro
	p.lastID++
	p.card = &card{id: p.lastID, text: a.describe(c), command: c, about: a.situation(), untilMS: a.now() + cardLifeMS}
	a.tellPedro()
	return &auction.APIError{Code: codeNeedsTap, Message: "The phone now shows: " + p.card.text + ". It happens only if the host taps Yes"}
}

// AnswerCard runs the card's action, exactly as stored, or drops it.
func (a *Auction) AnswerCard(id int, yes bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	p := &a.pedro
	if p.card == nil || p.card.id != id {
		return notNow("That question is gone. Nothing was done")
	}
	c := p.card.command
	p.card = nil
	if !yes {
		a.tellPedro()
		return nil
	}
	err := a.do(c)
	a.tellPedro()
	return err
}

// dropStaleCard removes a card when what it was about has changed.
func (a *Auction) dropStaleCard() {
	if c := a.pedro.card; c != nil && c.about != a.situation() {
		a.pedro.card = nil
	}
}

// situation is everything a card's text depends on. The steps of the clock are
// left out, so a card does not vanish when bidding goes on to "going once".
func (a *Auction) situation() string {
	s := &a.state
	phase := s.Phase
	if phase == auction.PhaseGoingOnce || phase == auction.PhaseGoingTwice {
		phase = auction.PhaseBidding
	}
	return fmt.Sprint(phase, s.CurrentLot, s.Steal, s.HighBid, s.HighBidder, len(s.Winners), s.Pot, s.Bank, s.UndoTarget())
}

func (a *Auction) describe(c auction.Command) string {
	s := &a.state
	names := map[string]string{}
	for _, p := range s.Players {
		names[p.ID] = p.Name
	}
	switch c.Action {
	case auction.ActStart:
		return "next one started"
	case auction.ActBid:
		if c.Override {
			return fmt.Sprintf("%s bids $%d, more than their balance", names[c.Player], c.Amount)
		}
		return fmt.Sprintf("%s bids $%d", names[c.Player], c.Amount)
	case auction.ActSold:
		return fmt.Sprintf("Sell to %s for $%d", names[s.HighBidder], s.HighBid)
	case auction.ActTransfer:
		return fmt.Sprintf("%s gives %s $%d", names[c.From], names[c.Player], c.Amount)
	case auction.ActSettle:
		return fmt.Sprintf("%s pays $%d", names[s.HighBidder], s.HighBid)
	case actToggleBanter:
		if a.live.on {
			return "jokes on"
		}
		return "jokes off"
	case auction.ActGift:
		return "Give this item to " + names[c.Player]
	case auction.ActPayout:
		return fmt.Sprintf("Pay out $%d to everyone", s.Payout.PerPerson)
	case auction.ActContinue:
		return "Go on after the payout"
	case auction.ActUndo:
		return a.describeUndo()
	case auction.ActSkip:
		if s.Phase == auction.PhaseStealPick {
			return fmt.Sprintf("No steal for %s", names[s.HighBidder])
		}
	case auction.ActSteal:
		for _, w := range s.Winners {
			if w.Lot == c.Lot {
				return fmt.Sprintf("%s takes %s from %s for $%d", names[s.HighBidder], w.Name, names[w.Player], s.HighBid)
			}
		}
	}
	return strings.ReplaceAll(strings.TrimPrefix(c.Action, "toggle_"), "_", " ")
}

// describeUndo says what an undo takes back when that is money or a prize.
func (a *Auction) describeUndo() string {
	s := &a.state
	back, err := a.decide(auction.Command{Action: auction.ActUndo})
	if err != nil {
		return "undo"
	}
	before := auction.Apply(*s, back[0])
	if auction.SameMoney(*s, before) {
		return "undo"
	}
	var text string
	switch {
	case len(s.Winners) > len(before.Winners):
		last := s.Winners[len(s.Winners)-1]
		text = fmt.Sprintf("Take %s back from %s", last.Name, a.playerName(last.Player))
	case before.Phase == auction.PhasePayout:
		text = "Undo the payout"
	case before.Phase == auction.PhaseStealPick:
		text = "Undo the choice of the steal"
	case before.Phase == auction.PhaseSettling:
		text = "Undo the chip-in"
	default:
		text = "Undo the sale and open the bidding again"
	}
	if s.Pot != before.Pot {
		text += fmt.Sprintf(", and the pot goes from $%d to $%d", s.Pot, before.Pot)
	}
	return text
}

func (a *Auction) playerName(id string) string {
	for _, p := range a.state.Players {
		if p.ID == id {
			return p.Name
		}
	}
	return id
}

// PedroReport names the CSV file for a report. Balances are for the phone only.
func (a *Auction) PedroReport(token, name string) (path string, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	path, ok = a.pedro.reports[name]
	if req := a.pedro.request; ok && name == "people" && token != "" && req != nil {
		req.private = true
	}
	return path, ok
}

func oneLine(s string) string {
	r := []rune(strings.Join(strings.Fields(strings.NewReplacer("*", "", "`", "", " — ", ", ", "—", ", ").Replace(s)), " "))
	if len(r) > 200 {
		r = append(r[:199], '…')
	}
	return string(r)
}
