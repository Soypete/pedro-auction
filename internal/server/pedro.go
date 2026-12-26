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
	Ask(ctx context.Context, p pilot.Prompt) (string, error)
}

// gate is Kei, seen from the auction: nil means that Pi may use the tool.
type gate interface {
	Allow(ctx context.Context, tool string) error
}

// pedro is the slow lane: one request at a time, from the phone or the mic, for
// Pi. All fields are protected by Auction.mu, which is never held while Pi works.
type pedro struct {
	started bool // Pi has been ready at least once
	agent   agent
	PedroSetup
	ctx    context.Context
	last   chan struct{} // closed when Pi has finished his last request
	acting *request      // the one whose tool calls count now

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
	round  int // see asOf
	shows  int
	marks  []mark
}

// askWindow is the time in which the next phrase belongs to Pedro.
type askWindow struct {
	fromMS, untilMS int64
	speaking        bool   // the auctioneer is talking, so the time has not started
	prefix          string // the start of a request that was cut off
	asked           asOf   // when that was
	over            bool   // time is up; only a phrase that began before may still come
}

// request is what Pi is working on, and how much it may still do.
type request struct {
	text   string
	moment string // what it is about, for the log
	turn   *turn  // set for the show: then tool is the only one he may use
	tool   string
	begun  int64
	asked  asOf // the auction it was made for
	stop   context.CancelFunc
	slow   bool // stopped because an item was due

	cancelled bool // the host stopped Pedro

	actions int
	undone  bool
	outcome string // what the last action did, for the phone
	byKei   bool   // Kei stopped it, and the outcome tells the host what to do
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

// PedroSetup says what Pedro may do. A nil Gate means that no Kei is set up and
// the app's own rules are the only ones.
type PedroSetup struct {
	Reports  map[string]string // CSV file by report name
	Thinking string            // Pi's thinking level for the host's requests
	Show     bool              // Pedro runs the auction, not only answers
	Gate     gate
	Decided  func(Decision) // gets every decision, one at a time
}

// EnablePedro is startup-only. Without it the phone shows no Ask Pedro and the
// host runs the auction.
func (a *Auction) EnablePedro(ctx context.Context, pi agent, setup PedroSetup) {
	a.pedro = pedro{agent: pi, ctx: ctx, PedroSetup: setup}
	a.show = show{enabled: setup.Show, on: setup.Show}
	a.remember() // the first words may come before the first event
}

// pedroView is the phone's part of the state. The heard words go no further.
type pedroView struct {
	Ready     bool      `json:"ready"`
	Show      string    `json:"show"` // see showState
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
	if p.agent == nil || !p.started && !p.agent.Ready() && !a.show.enabled {
		return nil // the phone shows no Pedro until he has started once
	}
	v := &pedroView{Ready: p.agent.Ready(), Show: a.showState(), Listening: p.window != nil && !p.window.over, WakeWord: !p.wakeOff, Thinking: p.request != nil, Note: p.note, Heard: p.heard, Answer: p.answer, Private: p.private}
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
	a.startPedro(text, a.asOf())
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
	a.dropCard("replaced")
	p.note, p.heard, p.answer, p.private = "", "", "", false
	p.speech.drop()
}

// SlowLane is the mic's way to Pedro. It is called with every transcript, before
// names and commands are looked for, and says whether the clip was for Pedro. It
// returns at once; asked is the auction when the recording started, and what was
// said counts for that one. Only two things are for him: the first phrase that began after a tap on
// Ask Pedro, and a phrase that starts with his name.
func (a *Auction) SlowLane(text string, asked asOf, startedMS, clipMS int64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pedro.agent == nil {
		return false
	}
	if stop, resume := listen.RunShow(text); a.show.enabled && (stop || resume && !a.pedro.wakeOff) {
		// At once, without asking Pi, whatever he is doing. "Stop" holds whatever else
		// has happened, unless somebody has used the same button since.
		if asked.shows != a.pedro.shows || resume && asked.round != a.pedro.round {
			a.pedro.note = movedOn
			a.tellPedro()
		} else if err := a.setShow(resume); err != nil {
			a.pedro.note = "The clock did not change. Use the buttons"
			a.tellPedro()
		}
		return true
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
			if w.prefix != "" {
				asked = w.asked
			}
			a.startPedro(strings.TrimSpace(w.prefix+" "+text), asked)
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
			a.pedro.window.prefix, a.pedro.window.asked, a.pedro.heard = text, asked, text
		}
		a.tellPedro()
	default:
		a.startPedro(text, asked)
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
func (a *Auction) startPedro(text string, asked asOf) {
	a.clearPedro()
	a.dropTurn() // the host comes before the show
	ctx, stop := context.WithCancel(a.pedro.ctx)
	req := &request{text: text, moment: momentQuestion, begun: a.now(), asked: asked, stop: stop}
	a.pedro.request, a.pedro.heard = req, text
	a.shareModel()
	a.tellPedro()
	a.put(ctx, req, pilot.Prompt{Text: text, Thinking: a.pedro.Thinking}, func(answer string, err error) {
		stop()
		a.finishPedro(req, answer, err)
	})
}

// put hands one request to Pi as soon as he has finished or dropped the one
// before, so that a late tool call can never count for the next request. The
// caller holds mu; done runs with mu held.
func (a *Auction) put(ctx context.Context, req *request, prompt pilot.Prompt, done func(string, error)) {
	pi, before, finished := a.pedro.agent, a.pedro.last, make(chan struct{})
	a.pedro.last = finished
	go func() {
		defer close(finished)
		if before != nil {
			<-before
		}
		a.mu.Lock()
		a.pedro.acting = req
		a.mu.Unlock()
		answer, err := pi.Ask(ctx, prompt)
		a.mu.Lock()
		defer a.mu.Unlock()
		a.pedro.acting = nil
		done(answer, err)
	}()
}

// shareModel keeps the jokes off the model while Pedro needs it.
func (a *Auction) shareModel() {
	a.holdBanter(a.pedro.request != nil || a.showOn() && a.pedro.agent.Ready())
}

func (a *Auction) finishPedro(req *request, answer string, err error) {
	p := &a.pedro
	p.request = nil
	a.shareModel()
	answer = oneLine(answer)
	switch {
	case req.cancelled:
	case req.byKei:
		p.answer = req.outcome // not left to the model
	case errors.Is(err, pilot.ErrSlow), req.slow:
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
		p.answer, p.private = answer, req.private || !speakable(answer) || !speakable(req.text) || a.ledger().Check(answer) != nil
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
	a.shareModel()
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
		a.dropCard("nobody answered")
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
// is or will be, undo included. Going on after a payout waits as well: only people
// can see that the change is out.
func (a *Auction) needsYes(c auction.Command) (bool, error) {
	events, err := a.decide(c)
	if err != nil {
		return false, err
	}
	after := a.state
	for _, ev := range events {
		after = auction.Apply(after, ev)
	}
	return c.Override || c.Action == auction.ActContinue || !auction.SameMoney(a.state, after), nil
}

// PedroDo carries out an action that Pi asked for, or turns it into a card for
// the host's tap. This is the only way Pi can act, whatever its prompt says.
func (a *Auction) PedroDo(ctx context.Context, token string, c auction.Command) error {
	a.mu.Lock()
	req, err := a.pedroMay(token, c)
	a.mu.Unlock()
	if err != nil {
		return err
	}
	// Kei is asked without holding up the auction, so everything is looked at again.
	if err := a.PedroMayUse(ctx, token, c.Action); err != nil {
		a.mu.Lock()
		defer a.mu.Unlock()
		req.stopped, req.outcome = true, err.Error()
		return err
	}
	a.mu.Lock()
	var due chan struct{}
	if req.turn != nil {
		due = req.turn.due
	}
	a.mu.Unlock()
	if due != nil { // Pi is early
		select {
		case <-due:
		case <-ctx.Done():
			return notNow("That request is over")
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if now, err := a.pedroMay(token, c); err != nil {
		return err
	} else if now != req {
		return notNow("That request is over")
	}
	p := &a.pedro
	req.actions++
	if req.turn != nil {
		return a.showDo(req.turn, c)
	}
	err = a.pedroDo(req, c)
	a.decidedDo(req, c, err)
	if err == nil {
		req.asked = a.asOf() // his own action is no surprise to him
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

// pedroMay finds the request that a tool call belongs to, or says why it may not
// act. The caller holds mu.
func (a *Auction) pedroMay(token string, c auction.Command) (*request, error) {
	p := &a.pedro
	req := p.acting
	if p.agent == nil || !p.agent.Owns(token) {
		return nil, notNow("This Pi can only look. Use the host page, or Ask Pedro there")
	}
	var err error
	switch {
	case req == nil, req.cancelled, req.turn != nil && req.turn.over, req.turn == nil && req != p.request:
		return nil, notNow("No request is open")
	case req.turn != nil && c.Action != req.tool:
		err = notNow("The auctioneer may not do that now")
	case a.outdated(req.asked, c):
		err = notNow(movedOn)
		req.stopped, req.outcome = true, err.Error()
	case req.stopped || req.actions >= mostActions:
		err = notNow("Nothing more in this request. Tell the host")
	}
	if err != nil {
		a.decidedDo(req, c, err)
	}
	return req, err
}

// decidedDo logs how a tool call ended.
func (a *Auction) decidedDo(req *request, c auction.Command, err error) {
	d := Decision{Event: req.moment, Tool: c.Action, Args: arguments(c), Decision: allowed, By: byRules, MS: a.now() - req.begun}
	var rule *auction.APIError
	switch {
	case errors.As(err, &rule) && rule.Code == codeNeedsTap:
		d.Decision, d.Card = waiting, a.pedro.lastID
	case errors.As(err, &rule):
		d.Decision, d.Reason = denied, rule.Code // the message may hold a balance
	case err != nil:
		d.Decision, d.Reason = denied, "not saved"
	}
	a.decided(d)
}

const movedOn = "The auction has moved on since that was asked. Ask again"

const keiSaysNo = "Kei does not let Pedro do that. "

// keiNo tells the host what to do instead.
func keiNo(tool string) string {
	if tool == auction.ActContinue {
		return keiSaysNo + "When the change is out, tap Continue"
	}
	return keiSaysNo + "Use the button on this page"
}

// PedroMayUse asks Kei about one tool call. Without Kei everything that the app's
// rules allow is allowed; with Kei no answer is a no.
func (a *Auction) PedroMayUse(ctx context.Context, token, tool string) error {
	if a.pedro.Gate == nil {
		return nil
	}
	err := a.pedro.Gate.Allow(ctx, tool)
	a.mu.Lock()
	defer a.mu.Unlock()
	d := Decision{Event: "terminal", Tool: tool, Decision: allowed, By: byKei}
	req := a.pedro.acting
	if req != nil && !a.pedro.agent.Owns(token) {
		req = nil
	}
	if req != nil {
		d.Event = req.moment
	}
	if err == nil {
		a.decided(d)
		return nil
	}
	d.Decision, d.Reason = denied, err.Error()
	a.decided(d)
	if strings.HasPrefix(tool, "read_") {
		return &auction.APIError{Code: codeKei, Message: "Kei does not let Pedro look that up"}
	}
	// The host's own buttons never ask Kei, so they are the way on.
	switch {
	case req == nil || req.cancelled:
	case req.turn == nil:
		req.stopped, req.byKei, req.outcome = true, true, keiNo(tool)
	case !req.turn.over && tool == req.tool && tool != auction.ActStart: // the app starts an item itself
		// The phone shows an answer before a note, so an old one makes way.
		p := &a.pedro
		p.note, p.heard, p.answer, p.private = keiNo(tool), "", "", false
		a.tellPedro()
	}
	return &auction.APIError{Code: codeKei, Message: keiNo(tool)}
}

// showDo carries out the one tool of a moment. What needs the host's Yes still
// waits for it.
func (a *Auction) showDo(t *turn, c auction.Command) error {
	a.wrote(t, "\n") // his words come before his tool call
	c = auction.Command{Action: c.Action}
	wait, err := a.needsYes(c)
	switch {
	case err != nil:
	case wait:
		t.acted = true
		err = a.askYes(c)
	default:
		t.acting = true
		err = a.do(c)
		t.acting = false
		if err == nil {
			t.blocked = t.blocked || t.lines == 0 // the app introduces it
			a.opened(t)
		}
	}
	a.decidedDo(t.request, c, err)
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
	return a.askYes(c)
}

// askYes puts an action on the phone, where it waits for the host.
func (a *Auction) askYes(c auction.Command) error {
	p := &a.pedro
	a.dropCard("replaced")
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
	d := Decision{Event: "card", Tool: c.Action, Args: arguments(c), Card: id, Decision: allowed, By: byHost}
	if !yes {
		d.Decision = denied
		a.decided(d)
		a.tellPedro()
		return nil
	}
	err := a.do(c)
	if err != nil {
		d.Decision, d.By, d.Reason = denied, byRules, "not saved"
		var rule *auction.APIError
		if errors.As(err, &rule) {
			d.Reason = rule.Code
		}
	}
	a.decided(d)
	a.tellPedro()
	return err
}

// dropStaleCard removes a card when what it was about has changed.
func (a *Auction) dropStaleCard() {
	if c := a.pedro.card; c != nil && c.about != a.situation() {
		a.dropCard("the auction moved on")
	}
}

// dropCard takes away a card that got no answer.
func (a *Auction) dropCard(why string) {
	if c := a.pedro.card; c != nil {
		a.pedro.card = nil
		a.decided(Decision{Event: "card", Tool: c.command.Action, Args: arguments(c.command), Card: c.id, Decision: denied, By: byApp, Reason: why})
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
	path, ok = a.pedro.Reports[name]
	if req := a.pedro.acting; ok && name == "people" && req != nil && a.pedro.agent.Owns(token) {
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
