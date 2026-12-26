package server

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/banter"
	"github.com/Soypete/pedro-auction/internal/listen"
	"github.com/Soypete/pedro-auction/internal/pilot"
	"github.com/Soypete/pedro-auction/internal/voice"
)

// The show: Pedro (Pi) is the auctioneer. The app says when something is due and
// what is true, Pi opens the item and finds the words. The app holds every line to
// the state before it is spoken, and goes on by itself when Pi is late, wrong or
// gone. Bids, the clock, winners and money never pass through here.

const (
	lateMS    = 2300 // Pi's time for one moment; then the app does it
	leadMS    = 3500 // before an item is due Pi is asked for it, so his words are ready
	cheerMS   = 3500 // for a cheer: the app has already called the sale
	noHurryMS = 8000 // for a moment where only the phone waits
	callMS    = 2000 // the app's own call after an event, about
	introMS   = 2800 // after an item was due, its first word must be on its way

	// Pauses before the next item, long enough for the TV to celebrate.
	afterSaleMS   = 6500
	afterStealMS  = 7500
	afterUnsoldMS = 4500
	afterChangeMS = 3000
	afterUndoMS   = 8000 // the host is correcting something

	payoutMS       = 6000  // after the sale's own calls
	changeMS       = 8000  // people are handing out money
	askAgainMS     = 60000 // a card nobody answered
	finaleMS       = 9000
	hostHasFloorMS = 2500 // a request of the host's may delay an item this long

	// While bids are open Pedro's voice shuts the mic, so he leaves gaps.
	crowdQuietMS = 6000  // nothing happened for so long
	bidGapMS     = 6000  // between two of his lines
	bidRoomMS    = 14000 // time left when he starts to think of a line
	speakRoomMS  = 6000  // time left when he has said it
	crowdLines   = 2     // in the quiet moments of one item

	openWords = 38
	lineWords = 14
	bidWords  = 9
	maxLines  = 3
)

// The moments, as they appear in the decision log.
const (
	momentOpen     = "open"
	momentBid      = "bid"
	momentQuiet    = "quiet"
	momentSold     = "sold"
	momentUnsold   = "unsold"
	momentSteal    = "steal"
	momentPick     = "steal_pick"
	momentPayout   = "payout"
	momentChange   = "making_change"
	momentFinale   = "finale"
	momentQuestion = "question" // the host asked
)

// show is protected by Auction.mu.
type show struct {
	enabled bool // set once, at startup
	on      bool // the host's switch
	begun   bool // the host has opened the first item of this run
	turn    *turn

	openAt  int64  // when the next item is due
	noOpen  string // why Pi will not open it; the app does when it is due
	askAt   int64  // when another moment is due, and which
	askFor  string
	lineEnd int64 // about when Pedro's last line ends
	crowd   int   // lines in the quiet moments of this item

	stolen  int   // the item of the last steal
	introBy int64 // by then the first word of an item's introduction must be out
	owed    auction.Event
}

// turn is one moment that Pi works on.
type turn struct {
	request  *request
	facts    banter.Facts
	begun    int64
	deadline int64
	seq      int // the event it belongs to
	stop     context.CancelFunc

	writing string // the sentence that is not finished yet
	lines   int
	blocked bool
	due     chan struct{} // set while Pi is early: his start waits until it is closed
	acting  bool          // its own start is being carried out
	acted   bool
	over    bool // nothing of it may be spoken or done any more
	said    bool
	written bool         // Pi has finished
	making  int          // clips on their way
	ready   []spokenLine // an introduction waits for its item
	last    chan struct{}
}

type spokenLine struct {
	line   string
	url    string
	length int64
}

// showOn says whether the auction runs by itself now. Pi need not be there: the app
// then does his part.
func (a *Auction) showOn() bool {
	return a.show.enabled && a.show.on && a.show.begun
}

// showState is for the phone: "" without a show, then waiting, on, alone (the app
// goes on without Pi) or off.
func (a *Auction) showState() string {
	switch s := &a.show; {
	case !s.enabled:
		return ""
	case !s.on:
		return "off"
	case !s.begun:
		return "waiting"
	case !a.pedro.agent.Ready():
		return "alone"
	}
	return "on"
}

// SetShow hands the auction to Pedro or back to the host. Stopping also silences
// him and pauses the clock, so nothing is sold while the host takes over.
func (a *Auction) SetShow(on bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.setShow(on)
}

func (a *Auction) setShow(on bool) error {
	s := &a.show
	if !s.enabled {
		return notNow("Pedro does not run this auction")
	}
	s.on = on
	a.pedro.shows++
	a.newRound() // whatever was asked before is over
	a.remember()
	a.decided(Decision{Event: "host", Tool: toolShow, Decision: map[bool]string{true: "started", false: "stopped"}[on], By: byHost})
	live := slices.Contains([]string{auction.PhaseBidding, auction.PhaseGoingOnce, auction.PhaseGoingTwice}, a.state.Phase)
	var err error
	if on {
		s.begun = true
		if live && a.state.Paused {
			err = a.do(auction.Command{Action: auction.ActResume})
		}
		if a.state.Phase == auction.PhaseReady {
			s.openAt = a.now() + 1000
		} else if moment, _ := phaseMoment(a.state.Phase); moment != "" {
			s.askFor, s.askAt = moment, a.now()+1000
		}
	} else {
		a.dropTurn()
		s.openAt, s.askAt, s.introBy, s.noOpen = 0, 0, 0, ""
		a.cutOff(a.now())
		a.pedro.window = nil
		if r := a.pedro.request; r != nil {
			r.cancelled = true // it may not start the clock again, or answer
			r.stop()
		}
		a.pedro.speech.drop()
		a.room.event("hush", []byte("{}"))
		if live && !a.state.Paused {
			err = a.do(auction.Command{Action: auction.ActPause})
		}
	}
	a.tellPedro()
	return err
}

// dropTurn ends what Pi is doing for the show; nothing of it is said or done.
func (a *Auction) dropTurn() {
	if t := a.show.turn; t != nil {
		t.over = true
		t.release()
		t.stop()
		a.show.turn = nil
	}
}

// release lets an early start go on.
func (t *turn) release() {
	if t.due != nil {
		close(t.due)
		t.due = nil
	}
}

// cutOff is told when the TV drops what Pedro was saying, so that nothing waits for
// the end of lines that nobody hears.
func (a *Auction) cutOff(now int64) { a.show.lineEnd = min(a.show.lineEnd, now) }

// showEvent is told about every event, after it was applied and before the app
// announces it.
func (a *Auction) showEvent(ev auction.Event) {
	s := &a.show
	if !s.enabled {
		return
	}
	a.cutOff(ev.TimeMS)
	switch ev.Type {
	case auction.EvMute, auction.EvUnmute, auction.EvVoiceMode:
		return
	case auction.EvStart, auction.EvResume:
		s.begun = true
	}
	opened := s.turn != nil && s.turn.acting && ev.Type == auction.EvStart
	if opened {
		s.turn.seq = ev.Seq
	} else {
		a.dropTurn() // whatever it was about is over
	}
	if ev.Type == auction.EvPause || ev.Type == auction.EvResume {
		return
	}
	s.openAt, s.askAt, s.introBy, s.noOpen = 0, 0, 0, ""
	if ev.Type == auction.EvStart {
		s.crowd = 0
	}
	now := ev.TimeMS
	due := func(moment string, in int64) { s.askFor, s.askAt = moment, now+in }
	switch a.state.Phase {
	case auction.PhaseReady:
		wait := int64(afterUnsoldMS)
		switch ev.Type {
		case auction.EvSold, auction.EvSettle, auction.EvGift:
			wait = afterSaleMS
			due(momentSold, 0)
		case auction.EvSteal:
			wait, s.stolen = afterStealMS, ev.Lot
			due(momentSteal, 0)
		case auction.EvUnsold:
			due(momentUnsold, 0)
		case auction.EvContinue:
			wait = afterChangeMS
		case auction.EvUndo:
			wait = afterUndoMS
		}
		if len(a.state.Queue) > 0 {
			s.openAt = now + wait
		}
	case auction.PhaseBidding:
		if ev.Type == auction.EvBid {
			due(momentBid, 0)
		}
	default:
		if moment, in := phaseMoment(a.state.Phase); moment != "" {
			due(moment, in)
		}
	}
}

// phaseMoment is the moment that belongs to a phase itself, and how long after its
// start it is due.
func phaseMoment(phase string) (moment string, in int64) {
	switch phase {
	case auction.PhaseStealPick:
		return momentPick, 0
	case auction.PhasePayout:
		return momentPayout, payoutMS
	case auction.PhaseMakingChange:
		return momentChange, changeMS
	case auction.PhaseTrade:
		return momentFinale, finaleMS
	}
	return "", 0
}

// tickShow does what is due. The caller holds mu.
func (a *Auction) tickShow(now int64) {
	s := &a.show
	if !a.showOn() {
		return
	}
	if s.introBy != 0 && now >= s.introBy {
		// The item is open and Pedro is still silent: the app introduces it.
		s.introBy = 0
		a.dropTurn()
		a.decided(Decision{Event: momentOpen, Tool: toolSay, Decision: appLine, By: byApp, Reason: "late"})
		a.cue(s.owed, "", false)
	}
	if t := s.turn; t != nil {
		if t.due != nil {
			if a.hostHasFloor(now) {
				a.dropTurn() // he is asked again when the host has finished
			} else if now >= s.openAt {
				t.release()
			}
			return
		}
		// The next item does not wait for the rest of what he was saying.
		due := s.openAt != 0 && now >= max(s.openAt, s.lineEnd) && t.request.moment != momentOpen
		if now < t.deadline || (t.acted || t.said) && !due {
			return
		}
		moment, said := t.request.moment, t.said
		a.dropTurn()
		if !said {
			a.missed(moment, "late")
			return
		}
	}
	if a.state.Paused || a.hostHasFloor(now) {
		return
	}
	pi := a.pedro.agent.Ready()
	if s.openAt != 0 {
		s.openAt = max(s.openAt, s.lineEnd+400) // he may still be cheering
	}
	early := pi && s.noOpen == "" && s.askAt == 0
	if s.openAt != 0 && (now >= s.openAt || early && now >= s.openAt-leadMS) && a.state.Phase == auction.PhaseReady {
		if s.noOpen != "" {
			a.missed(momentOpen, s.noOpen)
			return
		}
		if !pi {
			a.missed(momentOpen, "pi is down")
			return
		}
		if now > s.openAt+lateMS-hostHasFloorMS/2 {
			a.missed(momentOpen, "the host had the floor") // too late to ask Pi as well
			return
		}
		a.ask(momentOpen, now)
		return
	}
	if s.askAt != 0 && now >= s.askAt {
		moment := s.askFor
		s.askAt = 0
		if moment == momentPayout || moment == momentChange {
			s.askAt = now + askAgainMS
		}
		if pi && a.worthALine(moment, now) {
			a.ask(moment, now)
		}
		return
	}
	if pi && a.worthALine(momentQuiet, now) {
		s.crowd++
		a.ask(momentQuiet, now)
	}
}

// hostHasFloor says whether the host is busy with Pedro: speaking, looking at a
// card, or waiting for an answer. The answer may not hold up an item for long.
func (a *Auction) hostHasFloor(now int64) bool {
	p := &a.pedro
	if p.window != nil || p.card != nil {
		return true
	}
	if p.request == nil {
		return false
	}
	if s := &a.show; s.openAt != 0 && now > s.openAt+hostHasFloorMS && now > p.request.begun+hostHasFloorMS {
		p.request.stop()
		p.request.slow = true
	}
	return true
}

// worthALine keeps Pedro from talking over the bidders.
func (a *Auction) worthALine(moment string, now int64) bool {
	s, st := &a.show, &a.state
	switch moment {
	case momentPayout, momentChange:
		return true // he also has something to do
	}
	if st.Muted || !a.canSpeak() {
		return false
	}
	left := st.DeadlineMS - now
	switch moment {
	case momentBid:
		return st.Phase == auction.PhaseBidding && left >= bidRoomMS && now-s.lineEnd >= bidGapMS
	case momentQuiet:
		m := &a.mic
		return st.Phase == auction.PhaseBidding && left >= bidRoomMS && s.crowd < crowdLines && now-max(st.TimeMS, s.lineEnd) >= crowdQuietMS &&
			!m.busy && (m.clip == nil || now-m.clip.at >= 1500)
	}
	return true
}

func (a *Auction) canSpeak() bool { return a.tts != nil && a.voiceDir != "" }

// ask gives Pi one moment. The caller holds mu.
func (a *Auction) ask(moment string, now int64) {
	facts, text, tool := a.moment(moment)
	ctx, stop := context.WithCancel(a.pedro.ctx)
	if moment == momentOpen {
		now = a.show.openAt // people have waited since then
	}
	t := &turn{facts: facts, begun: now, deadline: now + lateMS, seq: a.state.Seq, stop: stop}
	t.request = &request{moment: moment, turn: t, tool: tool, begun: now, stop: stop, asked: a.asOf()}
	switch moment {
	case momentOpen:
		if a.now() < now {
			t.due = make(chan struct{})
		}
	case momentPayout, momentChange:
		t.deadline = now + noHurryMS
	case momentSold, momentSteal, momentUnsold, momentFinale:
		t.deadline = now + cheerMS
	}
	a.show.turn = t
	said := func(piece string) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.wrote(t, piece)
	}
	a.put(ctx, t.request, pilot.Prompt{Text: "MOMENT: " + text, Thinking: "off", Said: said}, func(_ string, err error) {
		stop()
		if t.over {
			return
		}
		a.wrote(t, "\n")
		if t.request.moment == momentOpen && !t.acted {
			a.dropTurn()
			a.show.noOpen = map[bool]string{true: "pi failed", false: "pi did not open it"}[err != nil]
			if a.now() >= a.show.openAt {
				a.missed(momentOpen, a.show.noOpen)
			}
			return
		}
		if err != nil {
			a.dropTurn()
			a.missed(moment, "pi failed")
			return
		}
		t.written = true
		a.closeTurn(t)
	})
}

// closeTurn makes room for the next moment when nothing more of this one is coming.
func (a *Auction) closeTurn(t *turn) {
	if t.written && t.making == 0 && a.show.turn == t {
		a.show.turn = nil
	}
}

// nextLot is the item that a spoken "start" would open.
func (a *Auction) nextLot() int {
	if len(a.state.Queue) == 0 {
		return 0
	}
	return a.state.Queue[0]
}

// missed does the app's part of a moment that Pi did not manage. The calls for
// bids and sales were already made, so only opening an item is left to do.
func (a *Auction) missed(moment, why string) {
	a.decided(Decision{Event: moment, Decision: appLine, By: byApp, Reason: why})
	if moment != momentOpen || a.state.Phase != auction.PhaseReady {
		return
	}
	waited := a.now() - a.show.openAt
	a.show.openAt, a.show.noOpen = 0, ""
	if err := a.do(auction.Command{Action: auction.ActStart}); err != nil {
		a.show.openAt = a.now() + 1000 // the disk may be full; the clock reports it
		return
	}
	a.decided(Decision{Event: moment, Tool: auction.ActStart, Decision: allowed, By: byApp, MS: waited})
}

// wrote takes the next piece of Pi's text and checks each finished sentence. The
// caller holds mu.
func (a *Auction) wrote(t *turn, piece string) {
	if t.over {
		return
	}
	t.writing += piece
	for {
		end := sentenceEnd(t.writing)
		if end == 0 {
			return
		}
		line := banter.Tidy(t.writing[:end])
		t.writing = t.writing[end:]
		if line != "" {
			a.sentence(t, line)
		}
	}
}

// sentenceEnd finds the end of the first whole sentence, or 0. A full stop counts
// when a space and then no number follow it: "4.50" and "Bag No. 2" go on. So its
// end is only known once the next word has begun, or the line is over.
func sentenceEnd(s string) int {
	for i, r := range s {
		if r == '\n' {
			return i + 1
		}
		if !strings.ContainsRune(".!?", r) || i+1 == len(s) || s[i+1] != ' ' && s[i+1] != '\n' {
			continue
		}
		if r != '.' || i+2 < len(s) && (s[i+2] < '0' || s[i+2] > '9') {
			return i + 1
		}
	}
	return 0
}

func (a *Auction) sentence(t *turn, line string) {
	if t.blocked || t.lines >= maxLines || !a.canSpeak() || a.state.Muted {
		return
	}
	err := t.facts.Check(line)
	if start, _ := listen.Start(line, a.nextLot(), a.state.Steal != 0); err == nil && start {
		err = banter.ErrClaim // the mic must never hear Pedro say it
	}
	if err != nil {
		t.blocked = true // what follows may lean on it
		a.decided(Decision{Event: t.request.moment, Tool: toolSay, Decision: denied, By: byCheck, Reason: err.Error()})
		return
	}
	t.facts.MostWord -= len(strings.Fields(line))
	t.lines++
	t.making++
	before, done := t.last, make(chan struct{})
	t.last = done
	cache := voice.Cache{Dir: a.voiceDir, Generator: a.tts}
	go func() {
		defer close(done)
		if before != nil {
			<-before
		}
		a.mu.Lock()
		stale := t.over || t.seq != a.state.Seq
		a.mu.Unlock()
		var path string
		var length time.Duration
		var err error
		if !stale { // the speech server also has bids to hear
			path, length, err = cache.Clip(voice.Line{Text: voice.Spoken(line)})
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		t.making--
		defer a.closeTurn(t)
		if stale || err != nil || t.over || t.seq != a.state.Seq {
			reason := "the moment had passed"
			if err != nil {
				reason = "no clip"
			}
			a.decided(Decision{Event: t.request.moment, Tool: toolSay, Decision: denied, By: byApp, Reason: reason})
			return
		}
		c := spokenLine{line, "/audio/" + filepath.Base(path), length.Milliseconds()}
		if t.request.moment == momentOpen && !t.acted {
			t.ready = append(t.ready, c)
			return
		}
		a.say(t, c)
	}()
}

// say plays a checked line. The TV puts it behind the call it is playing, and any
// new event cuts it off.
func (a *Auction) say(t *turn, c spokenLine) {
	s, st, now := &a.show, &a.state, a.now()
	if st.Muted {
		return
	}
	group := "show"
	switch t.request.moment {
	case momentBid, momentQuiet:
		group = "chat" // gives way to a bidder who is speaking
		// The host can change the asked price without an event.
		f, _, _ := a.moment(t.request.moment)
		if err := f.Check(c.line); err != nil {
			a.decided(Decision{Event: t.request.moment, Tool: toolSay, Decision: denied, By: byCheck, Reason: err.Error()})
			return
		}
		if st.DeadlineMS-now-c.length < speakRoomMS {
			a.decided(Decision{Event: t.request.moment, Tool: toolSay, Decision: denied, By: byApp, Reason: "too little time left"})
			return
		}
		if st.HighBid == 0 && a.prompts.asked != nil {
			a.prompts.asked[st.CurrentLot] = true // he has asked who wants it
		}
	}
	s.introBy = 0
	a.decided(Decision{Event: t.request.moment, Tool: toolSay, Decision: allowed, By: byCheck, Said: c.line, MS: now - t.begun})
	t.said = true
	s.lineEnd = max(now, s.lineEnd, st.TimeMS+callMS) + c.length
	a.room.speak(st.Seq+1, mustJSON(voice.Message{ID: st.Seq * 16, Group: group, Moment: a.spokenMoment(), URLs: []string{c.url}}))
}

// introduces says whether Pedro's own introduction takes the place of the app's.
// Its first clip may still be in the making; tickShow does not wait long for it.
func (a *Auction) introduces(ev auction.Event) bool {
	t := a.show.turn
	if ev.Type != auction.EvStart || t == nil || !t.acting || t.lines == 0 {
		return false
	}
	a.show.owed, a.show.introBy = ev, max(a.now()+300, t.begun+introMS)
	return true
}

// opened is told when Pi's own start went through.
func (a *Auction) opened(t *turn) {
	t.acted = true
	for _, c := range t.ready {
		a.say(t, c)
	}
	t.ready = nil
}

// moment gives the facts of a moment, the words for Pi, and the tool he may use.
func (a *Auction) moment(moment string) (f banter.Facts, text, tool string) {
	s := &a.state
	f = banter.Facts{Secrets: a.unsoldSecrets(), Players: a.playerNames(), Items: a.itemNames(), MostWord: lineWords, HasBid: s.HighBid != 0}
	leader := a.playerName(s.HighBidder)
	item := func(lot int) string {
		for _, p := range s.Prizes {
			if p.Lot == lot {
				f.Public = p.Name + ". " + p.Clue
				if p.Wrapped {
					return fmt.Sprintf("%s (wrapped, contents secret; clue: %s)", p.Name, p.Clue)
				}
				return fmt.Sprintf("%s (%s)", p.Name, p.Clue)
			}
		}
		return "a steal: the winner picks a prize that was already handed out"
	}
	switch moment {
	case momentOpen:
		tool, f.MostWord = auction.ActStart, openWords
		if auction.HostView(*s, a.now()).StealNext {
			f.Public = "Steal round. Sweet steal"
			return f, "open. Next is a steal round, not an item: whoever wins the bidding picks a prize that was already handed out, and its holder gets the money. Introduce the steal round in two short sentences, then call start.", tool
		}
		lot := s.Queue[0]
		f.Lot = lot
		return f, fmt.Sprintf("open. Next is item %d: %s. Introduce it in two short sentences, then call start.", lot, item(lot)), tool
	case momentBid:
		f.Names, f.MostWord = []string{leader}, bidWords
		next := a.asked()
		f.Lot, f.Amount, f.Ask = s.CurrentLot, s.HighBid, next
		return f, fmt.Sprintf("bid. %s just bid $%d for %s. The next bid is $%d. React and invite others: one line, at most 8 words.", leader, s.HighBid, item(s.CurrentLot), next), ""
	case momentQuiet:
		f.MostWord = bidWords
		next := a.asked()
		f.Lot, f.Amount, f.Ask = s.CurrentLot, s.HighBid, next
		if s.HighBidder == "" {
			return f, fmt.Sprintf("quiet. No bids yet for %s. The first bid is $%d. Make people want it: one line, at most 8 words.", item(s.CurrentLot), next), ""
		}
		f.Names = []string{leader}
		return f, fmt.Sprintf("quiet. %s leads with $%d for %s. The next bid is $%d. Wake up the crowd: one line, at most 8 words.", leader, s.HighBid, item(s.CurrentLot), next), ""
	case momentSold, momentSteal:
		if len(s.Winners) == 0 {
			break
		}
		w := s.Winners[len(s.Winners)-1]
		if moment == momentSteal {
			if i := slices.IndexFunc(s.Winners, func(w auction.Winner) bool { return w.Lot == a.show.stolen }); i >= 0 {
				w = s.Winners[i]
			}
		}
		winner := a.playerName(w.Player)
		f.Names, f.Sold, f.HasBid = []string{winner}, true, true
		what := item(w.Lot)
		if moment == momentSteal {
			return f, fmt.Sprintf("steal. %s just stole %s. Cheer in one line, at most 10 words. Do not say who had it before.", winner, what), ""
		}
		f.Lot, f.Amount = w.Lot, w.Price
		return f, fmt.Sprintf("sold. %s just got %s. Cheer in one line, at most 10 words.", winner, what), ""
	case momentUnsold:
		return f, "unsold. Nobody took that item; it comes back later. One cheerful line, at most 8 words. Tease nobody.", ""
	case momentPick:
		f.Names, f.Sold = []string{leader}, true
		return f, fmt.Sprintf("steal_pick. %s won the steal round and now picks a prize that was already handed out. Ask %s to pick: one line, at most 10 words.", leader, leader), ""
	case momentPayout:
		f.Payout, f.Amount = true, s.Payout.PerPerson
		if s.Payout.PerPerson == 0 {
			return f, "payout. The pot is still too small to share, so it stays and grows. Say that cheerfully in one line, at most 10 words, then call payout.", auction.ActPayout
		}
		return f, fmt.Sprintf("payout. The pot pays $%d to every player. Say so in one line, at most 10 words, then call payout.", s.Payout.PerPerson), auction.ActPayout
	case momentChange:
		f.Payout = true
		return f, "making_change. The money is being handed out. Say in one line, at most 10 words, to put it away and get ready, then call continue.", auction.ActContinue
	case momentFinale:
		f.Sold, f.MostWord = true, openWords
		return f, "finale. Every item is gone and the auction is over. Thank everybody and invite them to trade and share, in two short sentences.", ""
	}
	return f, moment + ". Say one short cheerful line.", ""
}

// clock formats the log's times.
func clock(ms int64) string { return time.UnixMilli(ms).Format("2006-01-02T15:04:05.000Z07:00") }
