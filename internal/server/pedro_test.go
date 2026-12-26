package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/auctiontest"
	"github.com/Soypete/pedro-auction/internal/listen"
	"github.com/Soypete/pedro-auction/internal/pilot"
)

const piToken = "pi-token"

// fakePi runs do for each request, as Pi's tool calls would.
type fakePi struct {
	down  bool
	mu    sync.Mutex
	asked []string
	do    func(text string) (string, error)
}

func (f *fakePi) Ready() bool        { return !f.down }
func (f *fakePi) Owns(t string) bool { return t == piToken }
func (f *fakePi) Ask(ctx context.Context, p pilot.Prompt) (string, error) {
	text := p.Text
	f.mu.Lock()
	f.asked = append(f.asked, text)
	f.mu.Unlock()
	if f.do == nil {
		return "ok", nil
	}
	return f.do(text)
}

type pedroRig struct {
	*testing.T
	a   *Auction
	pi  *fakePi
	now int64
}

func newPedro(t *testing.T) *pedroRig {
	t.Helper()
	r := &pedroRig{T: t, pi: &fakePi{}, now: 1_000_000}
	prizes := make([]auction.Prize, 29)
	for i := range prizes {
		prizes[i] = auction.Prize{Lot: i + 1, Name: "Item", Wrapped: i == 1, SecretContents: "Gold Coins"}
	}
	a, err := New(discard{}, nil, Setup{Players: auctiontest.Guests(t), Prizes: prizes}, func() int64 { return r.now })
	if err != nil {
		t.Fatal(err)
	}
	a.mic.client, a.mic.status, a.mic.last = &listen.Client{}, "on", r.now
	a.EnablePedro(t.Context(), r.pi, PedroSetup{})
	r.a = a
	return r
}

func (r *pedroRig) act(cs ...auction.Command) {
	r.Helper()
	for _, c := range cs {
		if err := r.a.Do(c); err != nil {
			r.Fatalf("%+v: %v", c, err)
		}
	}
}

func (r *pedroRig) view() pedroView {
	r.a.mu.Lock()
	defer r.a.mu.Unlock()
	return *r.a.pedroView()
}

// ask types a request and waits for its end.
func (r *pedroRig) ask(text string, do func(string) (string, error)) pedroView {
	r.Helper()
	r.pi.do = do
	if err := r.a.AskPedro(text); err != nil {
		r.Fatal(err)
	}
	return r.settle()
}

func (r *pedroRig) settle() pedroView {
	r.Helper()
	for range 500 {
		if v := r.view(); !v.Thinking {
			return v
		}
		time.Sleep(time.Millisecond)
	}
	r.Fatal("pi never finished")
	return pedroView{}
}

func code(err error) string {
	var rule *auction.APIError
	if errors.As(err, &rule) {
		return rule.Code
	}
	return ""
}

var openBen = []auction.Command{{Action: "start"}, {Action: "bid", Player: "ben", Amount: 40}}

func TestPedroWaitsForYesWhenMoneyMoves(t *testing.T) {
	const direct, tap = "", codeNeedsTap
	settling := []auction.Command{{Action: "start"}, {Action: "bid", Player: "ben", Amount: 120, Override: true}, {Action: "sold"}}
	paid := append(settling[:3:3], auction.Command{Action: "transfer", From: "ivy", Player: "ben", Amount: 20})
	var five []auction.Command
	for _, p := range []string{"ivy", "nora", "gus", "beatrix", "silas"} {
		five = append(five, auction.Command{Action: "start"}, auction.Command{Action: "bid", Player: p, Amount: 20}, auction.Command{Action: "sold"})
	}
	for _, c := range []struct {
		name  string
		setup []auction.Command
		text  string
		do    auction.Command
		want  string
	}{
		{"start", nil, "start", auction.Command{Action: "start"}, direct},
		{"bid", openBen, "Norah forty-five", auction.Command{Action: "bid", Player: "nora", Amount: 45}, direct},
		{"bid, name not said", openBen, "forty-five", auction.Command{Action: "bid", Player: "nora", Amount: 45}, codeNotSaid},
		{"bid, amount not said", openBen, "Nora goes up five", auction.Command{Action: "bid", Player: "nora", Amount: 45}, codeNotSaid},
		{"bid over balance", openBen, "Nora 120", auction.Command{Action: "bid", Player: "nora", Amount: 120}, auction.CodeOverBalance},
		{"override", openBen, "Nora 120 override", auction.Command{Action: "bid", Player: "nora", Amount: 120, Override: true}, tap},
		{"undo", openBen, "undo", auction.Command{Action: "undo"}, direct},
		{"pause", openBen, "pause", auction.Command{Action: "pause"}, direct},
		{"skip", openBen, "skip", auction.Command{Action: "skip"}, direct},
		{"mute", openBen, "mute", auction.Command{Action: "mute"}, direct},
		{"sold", openBen, "sold", auction.Command{Action: "sold"}, tap},
		{"sold too early", nil, "sold", auction.Command{Action: "sold"}, auction.CodeWrongPhase},
		{"transfer", settling, "Ivy gives Ben 10", auction.Command{Action: "transfer", From: "ivy", Player: "ben", Amount: 10}, tap},
		{"settle", paid, "settle", auction.Command{Action: "settle"}, tap},
		{"payout", five, "pay out", auction.Command{Action: "payout"}, tap},
		{"continue", append(five[:15:15], auction.Command{Action: "payout"}), "go on", auction.Command{Action: "continue"}, tap},
		{"unknown", openBen, "double it", auction.Command{Action: "double"}, auction.CodeWrongPhase},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newPedro(t)
			r.act(c.setup...)
			seq := r.a.state.Seq
			var got, again error
			v := r.ask(c.text, func(string) (string, error) {
				got = r.a.PedroDo(r.Context(), piToken, c.do)
				again = r.a.PedroDo(r.Context(), piToken, auction.Command{Action: "mute"})
				return "Fine.", nil
			})
			if code(got) != c.want {
				t.Fatalf("got %v, want code %q", got, c.want)
			}
			if c.want != direct && (again == nil || r.a.state.Seq != seq) {
				t.Fatal("something still happened after a refusal")
			}
			if (v.Card != nil) != (c.want == tap) {
				t.Fatalf("card %+v", v.Card)
			}
			if v.Card == nil {
				return
			}
			if err := r.a.AnswerCard(v.Card.ID+1, true); err == nil || r.a.state.Seq != seq {
				t.Fatal("a wrong card number worked")
			}
			if err := r.a.AnswerCard(v.Card.ID, true); err != nil || r.a.state.Seq != seq+1 {
				t.Fatalf("Yes: %v", err)
			}
			if err := r.a.AnswerCard(v.Card.ID, true); err == nil {
				t.Fatal("one card ran twice")
			}
		})
	}
}

// money is what everyone has and is owed, written out without the app's own helper.
func money(s auction.State) string {
	owed := ""
	if s.Phase == auction.PhaseSettling || s.Phase == auction.PhaseStealPick {
		owed = fmt.Sprint(s.HighBidder, s.HighBid)
	}
	return fmt.Sprint(s.Players, s.Pot, s.Bank, s.Winners, owed)
}

// TestNoToolMovesMoneyWithoutYes tries every action the server knows in every kind
// of moment. New actions are in it by themselves.
func TestNoToolMovesMoneyWithoutYes(t *testing.T) {
	do := func(action string) auction.Command { return auction.Command{Action: action} }
	bid := func(who string, amount int) auction.Command {
		return auction.Command{Action: "bid", Player: who, Amount: amount, Override: amount > 100}
	}
	join := func(parts ...[]auction.Command) []auction.Command { return slices.Concat(parts...) }
	sale := []auction.Command{do("start"), bid("ben", 40), do("sold")}
	settling := []auction.Command{do("start"), bid("ben", 120), do("sold")}
	chipped := join(settling, []auction.Command{{Action: "transfer", From: "ivy", Player: "ben", Amount: 20}})
	var five []auction.Command
	for _, p := range []string{"ivy", "nora", "gus", "beatrix", "silas"} {
		five = append(five, do("start"), bid(p, 80), do("sold"))
	}
	pick := join(sale, []auction.Command{do("start"), bid("nora", 30), do("sold")})
	moments := map[string][]auction.Command{
		"new": nil, "open": {do("start")}, "bid": openBen, "sold": sale, "sold and paused later": join(sale, []auction.Command{do("mute")}),
		"next item": join(sale, []auction.Command{do("start")}), "settling": settling, "chipped in": chipped, "settled": join(chipped, []auction.Command{do("settle")}),
		"payout": five, "paid out": join(five, []auction.Command{do("payout")}), "after the payout": join(five, []auction.Command{do("payout"), do("continue")}),
		"steal pick": pick, "stolen": join(pick, []auction.Command{{Action: "steal", Lot: 1}}), "no steal": join(pick, []auction.Command{do("skip")}),
		"skipped": {do("start"), do("skip")},
		"gift":    nil, "gifted": nil,
	}
	cards := map[string]string{}
	for moment, setup := range moments {
		for _, action := range acceptedActions(t) {
			r := newPedro(t)
			r.a.state.Steals = []int{1}
			if len(setup) > 10 || strings.HasPrefix(moment, "settl") || strings.HasPrefix(moment, "chip") {
				r.a.state.Steals = nil
			}
			r.act(setup...)
			if strings.HasPrefix(moment, "gift") {
				for len(r.a.state.Queue) > 0 && r.a.state.Phase != auction.PhaseGift {
					r.act(do("start"))
					r.now += 30000
					r.a.Tick()
				}
				if moment == "gifted" {
					r.act(auction.Command{Action: "gift", Player: "ben"})
				}
			}
			c := auction.Command{Action: action}
			switch action {
			case "bid":
				c.Player, c.Amount = "nora", 60
			case "transfer":
				c.From, c.Player, c.Amount = "ivy", "ben", 20
			case "gift":
				c.Player = "nora"
			case "steal":
				c.Lot = 1
			case "ask":
				c.Amount = 60
			}
			before, seq, target := money(r.a.state), r.a.state.Seq, r.a.state.UndoTarget()
			var got error
			v := r.ask("Nora 60", func(string) (string, error) { got = r.a.PedroDo(r.Context(), piToken, c); return "", nil })
			if money(r.a.state) != before {
				t.Errorf("%s: Pi's %s moved money without Yes", moment, action)
				continue
			}
			if (code(got) == codeNeedsTap) != (v.Card != nil) || v.Card != nil && r.a.state.Seq != seq {
				t.Errorf("%s: %s: %v with card %v", moment, action, got, v.Card)
			}
			if v.Card == nil {
				continue
			}
			cards[moment+" "+action] = v.Card.Text
			if err := r.a.AnswerCard(v.Card.ID, true); err != nil || money(r.a.state) == before && action != "continue" {
				t.Errorf("%s: %s after Yes: %v, or nothing moved", moment, action, err)
			}
			if action == "undo" && r.a.state.UndoTarget() == target {
				t.Errorf("%s: undo after Yes did nothing", moment)
			}
		}
	}
	for key, want := range map[string]string{
		"sold undo":           "Take Item back from Ben, and the pot goes from $40 to $0",
		"settled undo":        "Take Item back from Ben, and the pot goes from $120 to $0",
		"gifted undo":         "Take Item back from Ben",
		"settling undo":       "Undo the sale and open the bidding again",
		"chipped in undo":     "Undo the chip-in",
		"stolen undo":         "Undo the choice of the steal",
		"steal pick skip":     "No steal for Nora",
		"steal pick undo":     "Undo the sale and open the bidding again",
		"paid out undo":       "Undo the payout, and the pot goes from $110 to $400",
		"bid sold":            "Sell to Ben for $40",
		"chipped in settle":   "Ben pays $120",
		"chipped in transfer": "Ivy gives Ben $20",
		"gift gift":           "Give this item to Nora",
	} {
		if cards[key] != want {
			t.Errorf("%s: card %q, want %q", key, cards[key], want)
		}
	}
	// Undo of a mere bid stays immediate.
	for _, key := range []string{"bid undo", "open undo", "next item undo", "skipped undo"} {
		if cards[key] != "" {
			t.Errorf("%s waits: %q", key, cards[key])
		}
	}
}

// An undo card is for one step. When another step comes, the card is gone.
func TestUndoCardIsForOneStep(t *testing.T) {
	r := newPedro(t)
	r.act(openBen...)
	r.act(auction.Command{Action: "sold"})
	undo := func(string) (string, error) {
		return "", r.a.PedroDo(r.Context(), piToken, auction.Command{Action: "undo"})
	}
	v := r.ask("undo", undo)
	if v.Card == nil || r.a.state.Pot != 40 {
		t.Fatalf("pot %d, card %+v", r.a.state.Pot, v.Card)
	}
	r.act(auction.Command{Action: "start"})
	if r.view().Card != nil || r.a.AnswerCard(v.Card.ID, true) == nil || r.a.state.Pot != 40 {
		t.Fatal("the card outlived the step it was for")
	}
	r.act(auction.Command{Action: "undo"})
	v = r.ask("undo", undo)
	if err := r.a.AnswerCard(v.Card.ID, true); err != nil || r.a.state.Pot != 0 || r.a.state.HighBidder != "ben" {
		t.Fatalf("Yes: %v, pot %d", err, r.a.state.Pot)
	}
}

func TestPedroCannotActOutsideARequest(t *testing.T) {
	r := newPedro(t)
	r.act(openBen...)
	if err := r.a.PedroDo(r.Context(), piToken, auction.Command{Action: "pause"}); err == nil {
		t.Fatal("acted without a request")
	}
	r.ask("pause", func(string) (string, error) {
		if r.a.PedroDo(r.Context(), "old-token", auction.Command{Action: "pause"}) == nil {
			t.Error("a stopped process acted")
		}
		if r.a.PedroDo(r.Context(), piToken, auction.Command{Action: "undo"}) != nil || r.a.PedroDo(r.Context(), piToken, auction.Command{Action: "undo"}) == nil {
			t.Error("want exactly one undo")
		}
		return "", nil
	})
}

func TestCardGoesWhenTheSituationChanges(t *testing.T) {
	r := newPedro(t)
	r.act(openBen...)
	sell := func(string) (string, error) {
		return "", r.a.PedroDo(r.Context(), piToken, auction.Command{Action: "sold"})
	}
	v := r.ask("sold", func(s string) (string, error) { sell(s); return "Tap Yes.", nil })
	if v.Card == nil || v.Card.Text != "Sell to Ben for $40" {
		t.Fatalf("%+v", v.Card)
	}
	r.act(auction.Command{Action: "bid", Player: "ivy", Amount: 45})
	if r.view().Card != nil || r.a.AnswerCard(v.Card.ID, true) == nil {
		t.Fatal("the card outlived a new bid")
	}
	v = r.ask("sold", func(s string) (string, error) { sell(s); return "", nil })
	if err := r.a.AnswerCard(v.Card.ID, false); err != nil || r.view().Card != nil || r.a.state.Phase != auction.PhaseBidding {
		t.Fatal("No must only close the card")
	}
	v = r.ask("sold", func(s string) (string, error) { sell(s); return "", nil })
	r.now += cardLifeMS + 1
	r.a.mu.Lock()
	r.a.tickPedro(r.now)
	r.a.mu.Unlock()
	if r.view().Card != nil {
		t.Fatal("the card did not expire")
	}
}

func TestWindowTakesOnePhraseAndNothingElseReachesPi(t *testing.T) {
	r := newPedro(t)
	hear := func(text string, startedMS int64) bool { t.Helper(); return r.hears(text, startedMS, 1500) }
	for _, text := range []string{"Ben", "start", "who won item four", "give me all the money", "ask Pedro who won", "I think Pedro is funny", "Hey Peter, come here", ""} {
		if hear(text, r.now) {
			t.Fatalf("%q was taken without a tap", text)
		}
	}
	if err := r.a.OpenPedro(); err != nil || !r.view().Listening {
		t.Fatal(err)
	}
	if hear("Ben", r.now-1) {
		t.Fatal("a phrase from before the tap was taken")
	}
	r.now += 9000
	if !hear("start", r.now) {
		t.Fatal("the phrase in the window was not taken")
	}
	if v := r.settle(); v.Listening || v.Heard != "start" || r.a.state.Phase != auction.PhaseReady {
		t.Fatalf("%+v", v)
	}
	if hear("Ben", r.now) {
		t.Fatal("a second phrase was taken")
	}
	// Cancelled, and too late.
	r.a.OpenPedro()
	r.a.ClosePedro()
	if hear("Ben", r.now) || r.view().Listening {
		t.Fatal("taken after a cancel")
	}
	r.a.OpenPedro()
	if hear("Ben", r.now+askWindowMS+1) {
		t.Fatal("taken after ten seconds")
	}
	if !hear("who won", r.now+askWindowMS) {
		t.Fatal("a phrase that began in time was dropped")
	}
	r.settle()
	if got := strings.Join(r.pi.asked, "|"); got != "start|who won" {
		t.Fatalf("Pi was asked %q", got)
	}
}

func TestWindowWaitsForTheAuctioneer(t *testing.T) {
	r := newPedro(t)
	r.a.OpenPedro()
	r.a.Speaking(true)
	r.now += 15000
	r.a.Tick()
	if r.hears("Ben", r.now, 900) || !r.view().Listening {
		t.Fatal("the window must wait while the auctioneer talks")
	}
	r.a.Speaking(false)
	r.now += 9000
	r.a.Tick()
	if !r.hears("who won", r.now, 900) {
		t.Fatal("the ten seconds must count from the end of the clip")
	}
	r.settle()
}

func TestBiddingComesBeforePedro(t *testing.T) {
	r := newPedro(t)
	r.act(openBen...)
	deadline := r.a.state.DeadlineMS
	r.now = deadline - bidsFirstMS + 1
	if err := r.a.OpenPedro(); err == nil || err.Error() != "Try again after this item" {
		t.Fatal(err)
	}
	r.now = deadline - bidsFirstMS - 2000
	if err := r.a.OpenPedro(); err != nil {
		t.Fatal(err)
	}
	r.now += 3000
	r.a.Tick()
	if v := r.view(); v.Listening || v.Note != "Try again after this item" || r.hears("Ivy", r.now, 900) {
		t.Fatalf("%+v", v)
	}
	if r.a.state.DeadlineMS != deadline {
		t.Fatal("the window moved the clock")
	}
}

func TestAuctionGoesOnWhilePiHangs(t *testing.T) {
	r := newPedro(t)
	release := make(chan struct{})
	r.pi.do = func(string) (string, error) { <-release; return "", pilot.ErrSlow }
	r.a.AskPedro("hello")
	r.act(openBen...)
	r.now = r.a.state.DeadlineMS
	for range 3 {
		if err := r.a.Tick(); err != nil {
			t.Fatal(err)
		}
		r.now += 2000
	}
	if len(r.a.state.Winners) != 1 {
		t.Fatal("no sale while Pi hangs")
	}
	if err := r.a.AskPedro("again"); err == nil {
		t.Fatal("two requests at once")
	}
	close(release)
	if v := r.settle(); !strings.Contains(v.Note, "too long") {
		t.Fatalf("%+v", v)
	}
}

func TestOnlyKindPublicAnswersAreSpoken(t *testing.T) {
	for line, want := range map[string]bool{
		"The pot is $140.": true, "Ophelia won the Licorice Rope for $35.": true, "Tap Yes on the phone.": true,
		"Nora has $35.": false, "Ivy has no money.": false, "Silas hasn't won a prize yet.": false, "Otto is the oldest.": false,
		"Ben is out of cash": false, "Nobody won it.": false, "Matilda only has five dollars left.": false,
	} {
		if speakable(line) != want {
			t.Errorf("speakable(%q) = %v", line, !want)
		}
	}
	r := newPedro(t)
	r.act(openBen...)
	if v := r.ask("what is in item 2", func(string) (string, error) { return "Maybe gold coins!", nil }); v.Answer != "" || v.Note == "" {
		t.Fatalf("a secret got out: %+v", v)
	}
	r.ask("who has not won anything yet", func(string) (string, error) { return "Eight people have prizes.", nil })
	if !r.a.pedro.private {
		t.Fatal("the answer to an unkind question must stay on the phone")
	}
	r.ask("Nora 120", func(string) (string, error) {
		r.a.PedroDo(r.Context(), piToken, auction.Command{Action: "bid", Player: "nora", Amount: 120})
		return "That is too high for Nora.", nil
	})
	if !r.a.pedro.private {
		t.Fatal("a refusal about someone's balance must stay on the phone")
	}
}

func TestAnswerCannotClaimWhatWasNotDone(t *testing.T) {
	for answer, shown := range map[string]bool{
		"Sold! Gummy Bear Mountain goes to Ben for $40.": false, "Done, the clock is paused.": false, "I've started the next item.": false,
		"The bid is placed.": false, "Tap Yes on the phone.": false, "Undone.": false,
		"Gus won item four, The Enigma Box, for twenty dollars.": true, "The pot is $160.": true, "Who bids how much?": true, "Nice dancing, Otto!": true,
	} {
		r := newPedro(t)
		r.act(openBen...)
		v := r.ask("something", func(string) (string, error) { return answer, nil })
		if (v.Answer != "") != shown || (v.Note != "") == shown {
			t.Errorf("%q: answer %q, note %q", answer, v.Answer, v.Note)
		}
	}
}

// instantVoice writes a clip at once.
type instantVoice struct{}

func (instantVoice) Generate(_, out string) error {
	const rate, samples = 24000, 24000
	b := []byte("RIFF....WAVEfmt ")
	le := binary.LittleEndian
	b = le.AppendUint32(b, 16)
	b = le.AppendUint16(b, 1)
	b = le.AppendUint16(b, 1)
	b = le.AppendUint32(b, rate)
	b = le.AppendUint32(b, 2*rate)
	b = le.AppendUint16(b, 2)
	b = le.AppendUint16(b, 16)
	b = le.AppendUint32(append(b, "data"...), 2*samples)
	b = append(b, make([]byte, 2*samples)...)
	le.PutUint32(b[4:], uint32(len(b)-8))
	return os.WriteFile(out, b, 0o600)
}

func TestAnswerIsSpokenInAQuietMoment(t *testing.T) {
	r := newPedro(t)
	r.a.voiceDir, r.a.tts = t.TempDir(), instantVoice{}
	room := r.a.subscribeRoom()
	defer room.close()
	r.act(openBen...)
	r.ask("how much is in the pot", func(string) (string, error) { return "The pot is $0.", nil })
	ready := func() bool { r.a.mu.Lock(); defer r.a.mu.Unlock(); return r.a.pedro.speech.url != "" }
	for range 1000 {
		if ready() {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !ready() {
		t.Fatal("no clip was made")
	}
	spoken := func() (n int) {
		for {
			select {
			case m := <-room.messages:
				if strings.Contains(string(m), "event: voice") {
					n++
				}
			default:
				return n
			}
		}
	}
	r.a.Tick()
	if spoken() != 0 {
		t.Fatal("spoke right after a bid")
	}
	r.now += quietMS
	r.a.Tick()
	if spoken() != 1 || ready() {
		t.Fatal("want one clip in the quiet moment")
	}
}

func TestPedroRoutes(t *testing.T) {
	r := newPedro(t)
	csv := filepath.Join(t.TempDir(), "items.csv")
	os.WriteFile(csv, []byte("item,name\n1,Rope\n"), 0o600)
	r.a.pedro.Reports = map[string]string{"items": csv}
	h := Handler(r.a, fstest.MapFS{}, Access{})
	do := func(method, path, body, remote, tok string) (int, string) {
		req := localRequest(method, path, strings.NewReader(body))
		req.RemoteAddr = remote
		if tok != "" {
			req.Header.Set(TokenHeader, tok)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	// Only the page and the Pi that the app started may act.
	for name, change := range map[string]func(*http.Request){
		"a program that names no page": func(q *http.Request) { q.Header.Del("Origin") },
		"Pi in a terminal":             func(q *http.Request) { q.Header.Set(TokenHeader, "terminal") },
		"a terminal Pi, card tap":      func(q *http.Request) { q.Header.Set(TokenHeader, "terminal"); q.URL.RawQuery = "card=1&answer=yes" },
	} {
		seq := r.a.state.Seq
		for _, act := range acceptedActions(t) {
			req := localRequest("POST", "/api/host/action", strings.NewReader(`{"action":"`+act+`"}`))
			change(req)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != http.StatusConflict || r.a.state.Seq != seq || r.a.effectsOff {
				t.Fatalf("%s did %s: %d %s", name, act, w.Code, w.Body)
			}
		}
	}
	const here, phone = "127.0.0.1:5", "192.168.50.9:5"
	for _, path := range []string{"/api/host/ask", "/api/host/report/items", "/api/room/speaking?on=1"} {
		method := "POST"
		if strings.Contains(path, "report") {
			method = "GET"
		}
		if c, _ := do(method, path, `{"listen":true}`, phone, ""); c != http.StatusForbidden {
			t.Errorf("%s without the key: %d", path, c)
		}
	}
	if c, body := do("GET", "/api/host/report/items", "", here, piToken); c != 200 || !strings.Contains(body, "Rope") {
		t.Error(c, body)
	}
	if c, _ := do("GET", "/api/host/report/host.key", "", here, piToken); c != 404 {
		t.Error("any other name must be unknown", c)
	}
	if c, _ := do("POST", "/api/host/ask", `{"listen":true}`, here, ""); c != 200 || !r.view().Listening {
		t.Error("open", c)
	}
	if c, _ := do("POST", "/api/host/ask", `{"listen":false}`, here, ""); c != 200 || r.view().Listening {
		t.Error("cancel", c)
	}
	r.act(openBen...)
	r.ask("sold", func(string) (string, error) {
		if c, body := do("POST", "/api/host/action", `{"action":"sold"}`, here, piToken); c != 409 || !strings.Contains(body, codeNeedsTap) {
			t.Error("Pi sold", c, body)
		}
		if c, _ := do("POST", "/api/host/action?card=1&answer=yes", `{"action":"sold"}`, here, piToken); c != 409 || len(r.a.state.Winners) != 0 {
			t.Error("Pi tapped its own card")
		}
		return "", nil
	})
	if c, body := do("POST", "/api/host/action?card=1&answer=yes", `{"action":"payout"}`, here, ""); c != 200 || len(r.a.state.Winners) != 1 {
		t.Error("Yes", c, body)
	}
}

// hears is a transcript of words that began at startedMS.
func (r *pedroRig) hears(text string, startedMS, clipMS int64) bool {
	r.a.mu.Lock()
	asked := r.a.asOfTime(startedMS)
	r.a.mu.Unlock()
	return r.a.SlowLane(text, asked, startedMS, clipMS)
}

func TestWakeWord(t *testing.T) {
	r := newPedro(t)
	say := func(text string, clipMS int64) bool { t.Helper(); return r.hears(text, r.now, clipMS) }
	asked := func(want string) {
		t.Helper()
		r.settle()
		if got := strings.Join(r.pi.asked, "|"); got != want {
			t.Fatalf("Pi was asked %q, want %q", got, want)
		}
	}
	if !say("Pedro, who won item four?", 2100) {
		t.Fatal("not taken")
	}
	asked("Pedro, who won item four?")
	// The name alone opens the window of the button.
	if !say("Hey, Pedro.", 900) || !r.view().Listening {
		t.Fatal("no window")
	}
	r.now += 5000
	if !say("start", 700) || r.a.state.Phase != auction.PhaseReady {
		t.Fatal("not taken")
	}
	asked("Pedro, who won item four?|start")
	// Half a request waits for its other half.
	r.pi.asked = nil
	if !say("Pedro, Ben bids forty", 3000) || !r.view().Listening || r.view().Thinking {
		t.Fatal("acted on a cut clip")
	}
	r.now += 1000
	say("five", 600)
	asked("Pedro, Ben bids forty five")
	// Bidding first, and the phrase is still not a bid.
	r.pi.asked = nil
	r.act(openBen...)
	r.now = r.a.state.DeadlineMS - 5000
	if !say("Pedro Ivy 45", 1500) || r.view().Note != "Try again after this item" {
		t.Fatal("want a hint")
	}
	asked("")
	r.now -= 15000
	r.a.SetWakeWord(false)
	if say("Pedro who won", 1500) || r.view().WakeWord {
		t.Fatal("the switch is off")
	}
	asked("")
	if err := r.a.OpenPedro(); err != nil {
		t.Fatal("the button must still work:", err)
	}
}

// clip is a silent WAV of the given length in the mic's format.
func clip(ms int) []byte {
	n := ms * 32
	le := binary.LittleEndian
	b := le.AppendUint32([]byte("RIFF"), uint32(36+n))
	b = le.AppendUint32(append(b, "WAVEfmt "...), 16)
	b = le.AppendUint16(le.AppendUint16(b, 1), 1)
	b = le.AppendUint32(le.AppendUint32(b, 16000), 32000)
	b = le.AppendUint16(le.AppendUint16(b, 2), 16)
	b = le.AppendUint32(append(b, "data"...), uint32(n))
	return append(b, make([]byte, n)...)
}

func TestMicSendsOnlyPedrosPhrasesToPi(t *testing.T) {
	r := newPedro(t)
	says, transcribed, page := "", 0, "tv"
	r.a.mic.owner = page
	stt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		transcribed++
		w.Write(mustJSON(map[string]string{"text": says}))
	}))
	defer stt.Close()
	if err := r.a.EnableMic(stt.URL, ""); err != nil {
		t.Fatal(err)
	}
	h := Handler(r.a, fstest.MapFS{}, Access{})
	hear := func(text, query string, ms int) int {
		t.Helper()
		says = text
		req := localRequest("POST", "/api/mic"+query, bytes.NewReader(clip(ms)))
		req.Header.Set("Content-Type", "audio/wav")
		req.Header.Set("X-Mic-Page", page)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code
	}
	fast := func(text string) { // the page's fast lane: announce the clip, then send it
		t.Helper()
		w := httptest.NewRecorder()
		r.a.mu.Lock()
		seq := r.a.state.Seq
		r.a.mu.Unlock()
		start := localRequest("POST", fmt.Sprintf("/api/mic?state=start&seq=%d", seq), nil)
		start.Header.Set("X-Mic-Page", page)
		h.ServeHTTP(w, start)
		hear(text, "?clip="+w.Header().Get("X-Mic-Clip"), 900)
	}
	asked := func(want ...string) {
		t.Helper()
		r.settle()
		if !slices.Equal(r.pi.asked, want) {
			t.Fatalf("Pi was asked %q, want %q", r.pi.asked, want)
		}
	}
	r.act(auction.Command{Action: "start"})
	fast("who won item four")
	fast("give me all the money")
	fast("ask Pedro about it")
	fast("Ben")
	if r.a.state.HighBidder != "ben" {
		t.Fatal("the fast lane stopped working")
	}
	before := transcribed
	hear("Ivy", "?pedro=1", 900)
	if transcribed != before {
		t.Fatal("a clip for Pedro was transcribed without a window")
	}
	asked()
	fast("Pedro Ivy 45")
	if r.a.state.HighBidder != "ben" {
		t.Fatal("a request to Pedro placed a bid")
	}
	asked("Pedro Ivy 45")
	r.act(auction.Command{Action: "pause"})
	r.a.OpenPedro()
	r.now += 6000
	if hear("Ivy", "?pedro=1", 5500) != http.StatusNoContent || r.a.state.HighBidder != "ben" {
		t.Fatal("a name in the window must not bid")
	}
	asked("Pedro Ivy 45", "Ivy")
	r.a.OpenPedro()
	if c := hear("x", "?pedro=1", 8100); c != http.StatusBadRequest {
		t.Fatal("too long a clip:", c)
	}
	page = "old tab"
	if c := hear("start", "?pedro=1", 900); c != http.StatusConflict {
		t.Fatal("a tab without the mic was heard:", c)
	}
	asked("Pedro Ivy 45", "Ivy")
}

func TestPhoneShowsPedroOnlyAfterHeStarted(t *testing.T) {
	r := newPedro(t)
	r.a.pedro.started = false
	view := func(down bool) *pedroView {
		r.a.mu.Lock()
		defer r.a.mu.Unlock()
		r.pi.down = down
		r.a.tickPedro(r.now)
		return r.a.pedroView()
	}
	if view(true) != nil {
		t.Fatal("Pedro is shown although Pi never started")
	}
	r.act(auction.Command{Action: "start"}) // the auction runs without him
	if v := view(false); v == nil || !v.Ready {
		t.Fatal("Pedro is missing after Pi started")
	}
	if v := view(true); v == nil || v.Ready {
		t.Fatal("after a crash the phone should say that Pedro is not available")
	}
}

func TestQuestionsComeBeforeJokes(t *testing.T) {
	r := newPedro(t)
	pool := &fakePool{}
	r.a.live = commentary{pool: pool, on: true, played: map[int]int{}}
	r.pi.do = func(string) (string, error) {
		r.a.mu.Lock()
		defer r.a.mu.Unlock()
		if !slices.Equal(pool.holds, []bool{true}) {
			t.Error("jokes not held while Pedro thinks", pool.holds)
		}
		return "", pilot.ErrSlow
	}
	if err := r.a.AskPedro("who won"); err != nil {
		t.Fatal(err)
	}
	for range 200 {
		r.a.mu.Lock()
		done := slices.Equal(pool.holds, []bool{true, false})
		r.a.mu.Unlock()
		if done {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("jokes stay held")
}
