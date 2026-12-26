package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/pilot"
	"github.com/Soypete/pedro-auction/internal/voice"
)

// showPi answers every moment with say and calls tool when that is set.
type showPi struct {
	rig           *showRig
	mu            sync.Mutex
	down          bool
	hang          bool
	freeze        bool // speaks, then hangs
	err           error
	asked         []string
	running, most int
	say           func(moment string) (text, tool string)
	denied        []error
}

func (f *showPi) Ready() bool        { f.mu.Lock(); defer f.mu.Unlock(); return !f.down }
func (f *showPi) Owns(t string) bool { return t == piToken }
func (f *showPi) Ask(ctx context.Context, p pilot.Prompt) (string, error) {
	f.mu.Lock()
	f.asked = append(f.asked, p.Text)
	f.running++
	f.most = max(f.most, f.running)
	hang, freeze, fail, say := f.hang, f.freeze, f.err, f.say
	f.mu.Unlock()
	defer func() { f.mu.Lock(); f.running--; f.mu.Unlock() }()
	if hang {
		<-ctx.Done()
		return "", pilot.ErrStopped
	}
	if fail != nil {
		return "", fail
	}
	text, tool := say(p.Text)
	if p.Said != nil {
		for _, piece := range strings.SplitAfter(text, " ") {
			p.Said(piece)
		}
	}
	if freeze {
		<-ctx.Done()
		return "", pilot.ErrStopped
	}
	if tool != "" {
		err := f.rig.a.PedroDo(ctx, piToken, auction.Command{Action: tool, Player: "ben", Amount: 100})
		f.mu.Lock()
		f.denied = append(f.denied, err)
		f.mu.Unlock()
	}
	return text, nil
}

type showRig struct {
	*pedroRig
	pi   *showPi
	room *subscriber
	log  []Decision
}

func newShow(t *testing.T, say func(string) (string, string)) *showRig {
	t.Helper()
	r := &showRig{pedroRig: newPedro(t), pi: &showPi{say: say}}
	r.pi.rig = r
	dir, err := os.MkdirTemp("", "show") // a slow clip may outlive its test
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	r.a.voiceDir, r.a.tts = dir, instantVoice{}
	r.a.cues = make(chan voice.Cue, 64)
	r.a.EnablePedro(t.Context(), r.pi, PedroSetup{Show: true, Decided: func(d Decision) { r.log = append(r.log, d) }})
	r.room = r.a.subscribeRoom()
	t.Cleanup(r.room.close)
	r.a.Tick()
	return r
}

// pass lets time go by in the steps of the real clock, with Pi working in between.
func (r *showRig) pass(ms int64) {
	r.Helper()
	for end := r.now + ms; r.now < end; {
		r.a.mu.Lock() // Pi's side reads the clock with the lock held
		r.now += 100
		r.a.mu.Unlock()
		if err := r.a.Tick(); err != nil {
			r.Fatal(err)
		}
		r.idle()
	}
}

// idle waits until Pi and the clips are done, unless Pi hangs.
func (r *showRig) idle() {
	r.Helper()
	for range 2000 {
		r.a.mu.Lock()
		turn := r.a.show.turn
		busy := turn != nil && turn.due == nil && (!turn.written || turn.making > 0)
		r.a.mu.Unlock()
		r.pi.mu.Lock()
		hang := r.pi.hang || r.pi.freeze
		r.pi.mu.Unlock()
		if busy && hang {
			time.Sleep(3 * time.Millisecond) // let Pi get the request
			return
		}
		if !busy {
			return
		}
		time.Sleep(time.Millisecond)
	}
	r.Fatal("the turn never ended")
}

func (r *showRig) atOnce() int { r.pi.mu.Lock(); defer r.pi.mu.Unlock(); return r.pi.most }

func (r *showRig) phase() string { r.a.mu.Lock(); defer r.a.mu.Unlock(); return r.a.state.Phase }

func (r *showRig) lot() int { r.a.mu.Lock(); defer r.a.mu.Unlock(); return r.a.state.CurrentLot }

// spoken lists the clips the TV was sent, by group.
func (r *showRig) spoken() (groups []string) {
	for {
		select {
		case m := <-r.room.messages:
			if data, ok := strings.CutPrefix(string(m), "event: voice\ndata: "); ok {
				var v voice.Message
				json.Unmarshal([]byte(data), &v)
				groups = append(groups, v.Group)
			}
		default:
			return groups
		}
	}
}

func (r *showRig) cued() (kinds []string) {
	for {
		select {
		case c := <-r.a.cues:
			kinds = append(kinds, c.Kind)
		default:
			return kinds
		}
	}
}

func (r *showRig) logged(want func(Decision) bool) bool {
	r.a.mu.Lock()
	defer r.a.mu.Unlock()
	return slices.ContainsFunc(r.log, want)
}

func auctioneer(moment string) (string, string) {
	switch {
	case strings.HasPrefix(moment, "MOMENT: open"):
		return "What a treat, friends! Look at this one.", "start"
	case strings.HasPrefix(moment, "MOMENT: payout"):
		return "Treat money for everyone!", "payout"
	case strings.HasPrefix(moment, "MOMENT: making_change"):
		return "Pockets ready?", "continue"
	}
	return "Hooray for candy!", ""
}

func sellOne(r *showRig, player string) {
	r.Helper()
	r.act(auction.Command{Action: "bid", Player: player, Amount: 20}, auction.Command{Action: "sold"})
}

func TestPedroOpensTheNextItem(t *testing.T) {
	r := newShow(t, auctioneer)
	r.pass(60000)
	if r.phase() != auction.PhaseReady || len(r.pi.asked) != 0 {
		t.Fatal("the first item belongs to the host")
	}
	r.act(auction.Command{Action: "start"})
	sellOne(r, "ivy")
	r.cued()
	r.spoken()
	r.pass(afterSaleMS - 200)
	if r.phase() != auction.PhaseReady {
		t.Fatal("opened too early")
	}
	r.pass(600)
	if r.phase() != auction.PhaseBidding || r.lot() != 2 {
		t.Fatalf("phase %s, item %d", r.phase(), r.lot())
	}
	if got := r.spoken(); !slices.Equal(got, []string{"show", "show", "show"}) { // the cheer and two sentences
		t.Fatal(got)
	}
	if got := r.cued(); slices.Contains(got, auction.EvStart) {
		t.Fatal("both introduced the item")
	}
	if !r.logged(func(d Decision) bool { return d.Tool == "start" && d.Decision == allowed && d.By == byRules }) {
		t.Fatalf("%+v", r.log)
	}
}

// Whatever goes wrong with Pi, the item opens within three seconds, with the
// app's own introduction.
func TestAuctionNeverWaitsForPedro(t *testing.T) {
	quiet := func(string) (string, string) { return "Hooray for candy!", "" }
	for name, trouble := range map[string]func(r *showRig){
		"hangs":          func(r *showRig) { r.pi.hang = true },
		"is down":        func(r *showRig) { r.pi.down = true },
		"never came up":  func(r *showRig) { r.pi.down, r.a.pedro.started = true, false },
		"fails":          func(r *showRig) { r.pi.err = errors.New("no model") },
		"forgets":        func(r *showRig) { r.pi.say = quiet },
		"wrong tool":     func(r *showRig) { r.pi.say = func(string) (string, string) { return "", "sold" } },
		"wrong words":    func(r *showRig) { r.pi.say = func(string) (string, string) { return "Nora wins it!", "start" } },
		"no words":       func(r *showRig) { r.pi.say = func(string) (string, string) { return "", "start" } },
		"kei says no":    func(r *showRig) { r.a.pedro.Gate = gateFunc(func(string) error { return errors.New("denied") }) },
		"no more speech": func(r *showRig) { r.a.tts = nil },
	} {
		t.Run(name, func(t *testing.T) {
			r := newShow(t, auctioneer)
			r.act(auction.Command{Action: "start"})
			sellOne(r, "ivy")
			r.pi.mu.Lock()
			trouble(r)
			r.pi.mu.Unlock()
			r.cued()
			r.pass(afterSaleMS + 3000)
			if r.phase() != auction.PhaseBidding {
				t.Fatal("the auction stands still")
			}
			if got := r.cued(); !slices.Contains(got, auction.EvStart) {
				t.Fatalf("nobody introduced the item: %v", got)
			}
		})
	}
}

// "Pedro, stop" also ends a question he is working on: it may not go on with the
// clock behind the host's back.
func TestStopEndsAQuestion(t *testing.T) {
	r := newShow(t, auctioneer)
	r.act(auction.Command{Action: "start"})
	r.pi.mu.Lock()
	r.pi.hang = true
	r.pi.mu.Unlock()
	if err := r.a.AskPedro("resume the clock"); err != nil {
		t.Fatal(err)
	}
	if !r.a.SlowLane("Pedro, stop", r.now, 900) {
		t.Fatal("not taken")
	}
	if err := r.a.PedroDo(t.Context(), piToken, auction.Command{Action: "resume"}); err == nil {
		t.Fatal("a stopped question acted")
	}
	r.settle()
	r.a.mu.Lock()
	defer r.a.mu.Unlock()
	if !r.a.state.Paused || r.a.pedro.answer != "" {
		t.Fatalf("paused %v, answer %q", r.a.state.Paused, r.a.pedro.answer)
	}
}

// He was stopped during a payout; taking over again brings the payout back.
func TestShowGoesOnInAPayout(t *testing.T) {
	r := newShow(t, auctioneer)
	r.act(auction.Command{Action: "start"})
	r.a.mu.Lock()
	r.a.state.Phase, r.a.state.Payout = auction.PhasePayout, &auction.Payout{PerPerson: 5}
	r.a.mu.Unlock()
	r.a.SetShow(false)
	r.a.SetShow(true)
	r.pass(1200)
	if n := len(r.pi.asked); n == 0 || !strings.HasPrefix(r.pi.asked[n-1], "MOMENT: payout") {
		t.Fatalf("asked %q", r.pi.asked)
	}
}

// Pi is asked while the TV still celebrates; his start waits for the item's time,
// and an undo in between takes it away.
func TestEarlyStartWaits(t *testing.T) {
	r := newShow(t, auctioneer)
	r.act(auction.Command{Action: "start"})
	sellOne(r, "ivy")
	r.pass(afterSaleMS - leadMS + 300)
	last := func() string { r.pi.mu.Lock(); defer r.pi.mu.Unlock(); return r.pi.asked[len(r.pi.asked)-1] }
	for range 500 {
		if strings.HasPrefix(last(), "MOMENT: open") {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if r.phase() != auction.PhaseReady || !strings.HasPrefix(last(), "MOMENT: open") {
		t.Fatalf("phase %s, asked %q", r.phase(), last())
	}
	r.act(auction.Command{Action: "undo"})
	r.pass(500)
	var err error
	for range 500 { // his call ends on its own time
		r.pi.mu.Lock()
		if n := len(r.pi.denied); n > 0 {
			err = r.pi.denied[n-1]
		}
		r.pi.mu.Unlock()
		if err != nil {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if err == nil || r.lot() != 1 {
		t.Fatalf("the early start went through: %v, item %d", err, r.lot())
	}
}

// Pi gave up early; the app opens the item, and not before its time.
func TestEarlyFailureWaits(t *testing.T) {
	r := newShow(t, func(string) (string, string) { return "", "" })
	r.act(auction.Command{Action: "start"})
	sellOne(r, "ivy")
	r.pass(afterSaleMS - 200)
	if r.phase() != auction.PhaseReady {
		t.Fatal("too early")
	}
	r.pass(400)
	if r.phase() != auction.PhaseBidding {
		t.Fatal("not opened")
	}
}

// He cheers and then says nothing more: the next item is still on time.
func TestPedroStopsHalfway(t *testing.T) {
	r := newShow(t, func(string) (string, string) { return "Hooray for candy! And ", "" })
	r.pi.freeze = true
	r.act(auction.Command{Action: "start"})
	sellOne(r, "ivy")
	r.pass(afterSaleMS + 3000)
	if r.phase() != auction.PhaseBidding {
		t.Fatal("the auction stands still")
	}
}

// The host's card held the item up; there is no time left to ask Pi for it.
func TestItemAfterACard(t *testing.T) {
	r := newShow(t, auctioneer)
	r.act(auction.Command{Action: "start"})
	sellOne(r, "ivy")
	r.pass(1000)
	r.a.mu.Lock()
	r.a.askYes(auction.Command{Action: "undo"})
	id := r.a.pedro.lastID
	r.a.mu.Unlock()
	r.pass(afterSaleMS + 5000)
	if r.phase() != auction.PhaseReady {
		t.Fatal("the card should hold the next item")
	}
	if err := r.a.AnswerCard(id, false); err != nil {
		t.Fatal(err)
	}
	asked := len(r.pi.asked)
	r.pass(200)
	if r.phase() != auction.PhaseBidding || len(r.pi.asked) != asked {
		t.Fatalf("phase %s, asked %d more", r.phase(), len(r.pi.asked)-asked)
	}
	if !r.logged(func(d Decision) bool { return d.Card == id && d.Decision == denied && d.By == byHost }) {
		t.Fatalf("%+v", r.log)
	}
}

// Every card's end is in the log.
func TestUnansweredCardIsLogged(t *testing.T) {
	r := newShow(t, auctioneer)
	r.act(auction.Command{Action: "start"}, auction.Command{Action: "bid", Player: "ivy", Amount: 20})
	r.a.mu.Lock()
	r.a.askYes(auction.Command{Action: "sold"})
	r.a.mu.Unlock()
	r.act(auction.Command{Action: "sold"})
	if !r.logged(func(d Decision) bool { return d.Event == "card" && d.Card == 1 && d.Reason == "the auction moved on" }) {
		t.Fatalf("%+v", r.log)
	}
}

func TestReadingToolsAskKei(t *testing.T) {
	r := newShow(t, auctioneer)
	r.a.pedro.Gate = gateFunc(func(string) error { return errors.New("no") })
	for name, c := range map[string]struct {
		tool    string
		headers map[string]string
		ran     bool
	}{
		"the phone":             {"read_report", nil, true},
		"Pi's report":           {"read_report", map[string]string{TokenHeader: piToken}, false},
		"a terminal's report":   {"read_report", map[string]string{ToolHeader: "read_report"}, false},
		"the state for Pi":      {"read_state", map[string]string{TokenHeader: piToken}, true},
		"Pi's tool for a state": {"read_state", map[string]string{ToolHeader: "read_state"}, false},
	} {
		ran := false
		req := httptest.NewRequest("GET", "/", nil)
		for k, v := range c.headers {
			req.Header.Set(k, v)
		}
		asTool(r.a, c.tool, func(http.ResponseWriter, *http.Request) { ran = true })(httptest.NewRecorder(), req)
		if ran != c.ran {
			t.Errorf("%s: answered %v", name, ran)
		}
	}
}

type gateFunc func(string) error

func (f gateFunc) Allow(_ context.Context, tool string) error { return f(tool) }

type stuckVoice struct{ until chan struct{} }

func (v stuckVoice) Generate(string, string) error { <-v.until; return errors.New("too late") }

func TestSlowClipGivesWayToTheAppsIntroduction(t *testing.T) {
	r := newShow(t, auctioneer)
	r.act(auction.Command{Action: "start"})
	sellOne(r, "ivy")
	v := stuckVoice{make(chan struct{})}
	defer close(v.until)
	r.pass(2500)
	r.a.mu.Lock()
	r.a.tts, r.a.show.openAt = v, r.now
	r.a.mu.Unlock()
	r.cued()
	for range 45 { // he may still be cheering
		r.a.mu.Lock()
		r.now += 100
		r.a.mu.Unlock()
		r.a.Tick()
		time.Sleep(2 * time.Millisecond)
	}
	if got := r.cued(); r.phase() != auction.PhaseBidding || !slices.Equal(got, []string{auction.EvStart}) {
		t.Fatalf("phase %s, cues %v", r.phase(), got)
	}
}

func TestShowMovesNoMoneyWithoutYes(t *testing.T) {
	r := newShow(t, auctioneer)
	for i, p := range []string{"ivy", "nora", "gus", "beatrix", "silas"} {
		if i == 0 {
			r.act(auction.Command{Action: "start"})
		} else {
			r.pass(afterSaleMS + 1000)
		}
		r.act(auction.Command{Action: "bid", Player: p, Amount: 100}, auction.Command{Action: "sold"})
	}
	before := money(r.a.state)
	r.pass(payoutMS + 500)
	v := r.view()
	if r.phase() != auction.PhasePayout || v.Card == nil || money(r.a.state) != before {
		t.Fatalf("phase %s, card %+v", r.phase(), v.Card)
	}
	if !r.logged(func(d Decision) bool { return d.Tool == "payout" && d.Decision == waiting }) {
		t.Fatalf("%+v", r.log)
	}
	if err := r.a.AnswerCard(v.Card.ID, true); err != nil || money(r.a.state) == before {
		t.Fatal("Yes must pay", err)
	}
	r.pass(changeMS + 500)
	if v = r.view(); v.Card == nil || r.phase() != auction.PhaseMakingChange {
		t.Fatalf("going on after the change waits for the host: %s %+v", r.phase(), v.Card)
	}
	r.pass(20000)
	if r.phase() != auction.PhaseMakingChange {
		t.Fatal("went on without the host")
	}
}

func TestShowMayNotUseOtherTools(t *testing.T) {
	for _, tool := range []string{"bid", "sold", "skip", "undo", "gift", "transfer", "steal", "mute", "resume"} {
		r := newShow(t, func(string) (string, string) { return "", tool })
		r.act(auction.Command{Action: "start"}, auction.Command{Action: "bid", Player: "ivy", Amount: 20})
		r.pass(200)
		if len(r.pi.denied) != 1 || code(r.pi.denied[0]) != codeNotNow || r.a.state.HighBid != 20 || r.phase() != auction.PhaseBidding {
			t.Errorf("%s: %v", tool, r.pi.denied)
		}
		if !r.logged(func(d Decision) bool { return d.Tool == tool && d.Decision == denied && d.By == byRules }) {
			t.Errorf("%s: not in the log: %+v", tool, r.log)
		}
	}
}

func TestBidderComesBeforePedro(t *testing.T) {
	r := newShow(t, auctioneer)
	r.act(auction.Command{Action: "start"})
	r.pi.mu.Lock()
	r.pi.hang = true
	r.pi.mu.Unlock()
	for i, p := range []string{"ivy", "ben", "nora", "gus"} { // overlapping bids
		if err := r.a.Do(auction.Command{Action: "bid", Player: p, Amount: 20 + 5*i}); err != nil {
			t.Fatal(err)
		}
		r.pass(100)
	}
	if r.a.state.HighBidder != "gus" || r.atOnce() > 1 {
		t.Fatalf("leader %s, %d requests at once", r.a.state.HighBidder, r.atOnce())
	}
	r.pass(lateMS + 200)
	// What was thought up for an old bid is never said.
	r.pi.mu.Lock()
	r.pi.hang, r.pi.say = false, func(string) (string, string) {
		r.a.Do(auction.Command{Action: "bid", Player: "ivy", Amount: 60})
		return "Hooray for candy!", ""
	}
	r.pi.mu.Unlock()
	r.spoken()
	r.a.mu.Lock()
	r.a.show.askFor, r.a.show.askAt = momentBid, r.now
	r.a.mu.Unlock()
	r.pass(100)
	if got := r.spoken(); slices.Contains(got, "chat") {
		t.Fatal("a stale line was spoken")
	}
}

func TestPedroLeavesGapsForBidders(t *testing.T) {
	r := newShow(t, func(m string) (string, string) { return "Hooray for candy!", "" })
	r.act(auction.Command{Action: "start"})
	r.spoken()
	r.pass(29000)
	if got := r.spoken(); len(got) != crowdLines {
		t.Fatalf("%d lines while nobody bid, want %d", len(got), crowdLines)
	}
	r.act(auction.Command{Action: "bid", Player: "ivy", Amount: 20}) // ten seconds are left
	r.pass(9000)
	if got := r.spoken(); slices.Contains(got, "chat") {
		t.Fatal("spoke in the last seconds")
	}
}

func TestHostTakesOver(t *testing.T) {
	r := newShow(t, auctioneer)
	r.act(auction.Command{Action: "start"}, auction.Command{Action: "bid", Player: "ivy", Amount: 20})
	if !r.a.SlowLane("Pedro, stop.", r.now, 900) {
		t.Fatal("not heard")
	}
	if v := r.view(); v.Show != "off" || !r.a.state.Paused || len(r.pi.asked) != 0 {
		t.Fatalf("%+v, paused %v, Pi was asked %v", v, r.a.state.Paused, r.pi.asked)
	}
	r.act(auction.Command{Action: "resume"}, auction.Command{Action: "sold"})
	r.pass(60000)
	if r.phase() != auction.PhaseReady || len(r.pi.asked) != 0 {
		t.Fatal("Pedro went on after he was stopped")
	}
	if err := r.a.SetShow(true); err != nil {
		t.Fatal(err)
	}
	r.pass(2000)
	if r.phase() != auction.PhaseBidding || r.lot() != 2 {
		t.Fatalf("phase %s after going on", r.phase())
	}
	r.a.SlowLane("Hey Pedro, stop", r.now, 900)
	r.a.SlowLane("Pedro go on", r.now, 900)
	if r.view().Show != "on" || r.a.state.Paused {
		t.Fatal("did not go on")
	}
}

func TestQuestionComesBeforeTheShow(t *testing.T) {
	r := newShow(t, auctioneer)
	r.act(auction.Command{Action: "start"})
	r.pi.mu.Lock()
	r.pi.hang = true
	r.pi.mu.Unlock()
	r.pass(crowdQuietMS + 200) // a line for the crowd is on its way
	r.pi.mu.Lock()
	n := len(r.pi.asked)
	r.pi.hang, r.pi.say = false, func(string) (string, string) { return "The pot is empty.", "" }
	r.pi.mu.Unlock()
	if err := r.a.AskPedro("how much is in the pot"); err != nil || n == 0 {
		t.Fatal(n, err)
	}
	if v := r.settle(); v.Answer == "" || r.pi.asked[len(r.pi.asked)-1] != "how much is in the pot" || r.pi.most != 1 {
		t.Fatalf("%+v, %d at once", v, r.pi.most)
	}
	// A question that Pi never answers holds an item up for a moment only.
	r.act(auction.Command{Action: "bid", Player: "ivy", Amount: 20}, auction.Command{Action: "sold"})
	r.pass(afterSaleMS - 100)
	r.pi.mu.Lock()
	r.pi.hang = true
	r.pi.mu.Unlock()
	r.a.AskPedro("who won item one")
	r.pi.mu.Lock()
	r.pi.hang = true
	r.pi.mu.Unlock()
	r.pass(3000)
	r.settle()
	r.pass(2500)
	if r.phase() != auction.PhaseBidding {
		t.Fatal("a question stopped the auction")
	}
}

func TestKeiDecidesEveryTool(t *testing.T) {
	var tools []string
	r := newShow(t, auctioneer)
	r.a.pedro.Gate = gateFunc(func(tool string) error {
		tools = append(tools, tool)
		if tool == "pause" {
			return errors.New("kei denied it: no_matching_policy")
		}
		return nil
	})
	r.act(openBen...)
	do := func(action string) (err error) {
		r.pi.say = func(string) (string, string) { return "", action }
		if e := r.a.AskPedro("please"); e != nil {
			t.Fatal(e)
		}
		r.settle()
		return r.pi.denied[len(r.pi.denied)-1]
	}
	if err := do("pause"); code(err) != codeKei || r.a.state.Paused {
		t.Fatalf("a denied call ran: %v", err)
	}
	if err := do("mute"); err != nil || !r.a.state.Muted {
		t.Fatal(err)
	}
	if !slices.Equal(tools, []string{"pause", "mute"}) || !r.logged(func(d Decision) bool {
		return d.Tool == "pause" && d.Decision == denied && d.By == byKei && strings.Contains(d.Reason, "no_matching_policy")
	}) {
		t.Fatalf("%v %+v", tools, r.log)
	}
}

// What Kei refuses, the host does with the button, and the phone says so.
func TestKeisNoLeavesTheButtons(t *testing.T) {
	asked := 0
	refuse := gateFunc(func(string) error { asked++; return errors.New("kei denied it: policy_deny") })
	r := newPedro(t)
	r.a.pedro.Gate = refuse
	r.act(openBen...)
	for _, words := range []string{"", "Sold! Ben has it.", "I could not do that."} {
		v := r.ask("sold", func(string) (string, error) {
			if err := r.a.PedroMayUse(r.Context(), piToken, "sold"); code(err) != codeKei || !strings.Contains(err.Error(), "Use the button") {
				t.Error(err)
			}
			if err := r.a.PedroDo(r.Context(), piToken, auction.Command{Action: "sold"}); err == nil {
				t.Error("it ran")
			}
			return words, nil
		})
		if v.Answer != keiNo("sold") || v.Card != nil || len(r.a.state.Winners) != 0 {
			t.Fatalf("%q: %+v", words, v)
		}
	}
	before := asked
	if r.act(auction.Command{Action: "sold"}); len(r.a.state.Winners) != 1 || asked != before {
		t.Fatal("the host's button asked Kei")
	}

	s := newShow(t, auctioneer)
	s.a.pedro.Gate = gateFunc(func(tool string) error {
		if tool == "continue" {
			return errors.New("kei denied it: no_matching_policy")
		}
		return nil
	})
	s.act(auction.Command{Action: "start"})
	s.a.mu.Lock()
	s.a.state.Phase, s.a.state.Pot, s.a.state.Payout = auction.PhasePayout, 145, &auction.Payout{PerPerson: 5, Total: 145}
	s.a.mu.Unlock()
	s.a.SetShow(false)
	s.a.SetShow(true)
	s.pass(1200)
	paid, v := money(s.a.state), s.view()
	if v.Card == nil || s.phase() != auction.PhasePayout {
		t.Fatalf("no card for the payout: %+v", v)
	}
	if err := s.a.AnswerCard(v.Card.ID, true); err != nil || money(s.a.state) == paid {
		t.Fatal("Yes must pay", err)
	}
	s.a.mu.Lock()
	s.a.pedro.answer = "an answer from before"
	s.a.mu.Unlock()
	s.pass(changeMS + 1500)
	if v := s.view(); v.Answer != "" || !strings.HasSuffix(v.Note, "tap Continue") || v.Card != nil || s.phase() != auction.PhaseMakingChange {
		t.Fatalf("the host is not told: %+v", v)
	}
	if s.act(auction.Command{Action: "continue"}); s.view().Note != "" {
		t.Fatal("the hint stayed after the button")
	}
}

func TestSentences(t *testing.T) {
	for in, want := range map[string]int{"Hello": 0, "Hello!": 0, "Hello! ": 6, "Wow!! Yes": 5, "It costs 4.50 now": 0, "Hi\nthere": 3, "Wait... what": 7, "Bag No. ": 0, "Bag No. 2 is next! Go": 18, "Yours. Go": 6} {
		if got := sentenceEnd(in); got != want {
			t.Errorf("%q: %d, want %d", in, got, want)
		}
	}
}
