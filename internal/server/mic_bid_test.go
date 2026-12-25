package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/auctiontest"
	"github.com/Soypete/pedro-auction/internal/voice"
)

type voiceHistory []auction.Event

func (l *voiceHistory) Append(e ...auction.Event) error { *l = append(*l, e...); return nil }

type voiceGame struct {
	*Auction
	t                *testing.T
	history          voiceHistory
	clock            atomic.Int64
	h                http.Handler
	phrase           atomic.Value
	entered, release chan struct{}
}

func newVoiceGame(t *testing.T, steals ...int) *voiceGame {
	t.Helper()
	t.Chdir(t.TempDir())
	g := &voiceGame{t: t, entered: make(chan struct{}), release: make(chan struct{})}
	g.clock.Store(1000)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		text := g.phrase.Load().(string)
		if text == "hang" {
			close(g.entered)
			select {
			case <-g.release:
			case <-r.Context().Done():
			}
			text = "Gus"
		}
		json.NewEncoder(w).Encode(map[string]string{"text": text})
	}))
	t.Cleanup(s.Close)
	t.Cleanup(func() {
		select {
		case <-g.release:
		default:
			close(g.release)
		}
	})
	var err error
	g.Auction, err = New(&g.history, nil, Setup{auctiontest.Guests(t), []auction.Prize{{Lot: 1}, {Lot: 2}, {Lot: 3}}, steals, nil}, g.clock.Load)
	if err != nil {
		t.Fatal(err)
	}
	if err = g.EnableMic(s.URL, ""); err != nil {
		t.Fatal(err)
	}
	g.h = Handler(g.Auction, fstest.MapFS{}, Access{})
	micPost(g.h, "127.0.0.1", "?state=claim", nil)
	return g
}
func (g *voiceGame) on() { micPost(g.h, "127.0.0.1", "?state=on", nil) }
func (g *voiceGame) act(action string, amt int) {
	g.t.Helper()
	if err := g.Do(auction.Command{Action: action, Amount: amt, Player: "ivy"}); err != nil {
		g.t.Fatal(err)
	}
	g.check()
}
func (g *voiceGame) check() {
	g.t.Helper()
	n := g.state.Pot + g.state.Bank
	for _, p := range g.state.Players {
		n += p.Balance
		if p.Balance < 0 {
			g.t.Fatal(p)
		}
	}
	if n != 3600 {
		g.t.Fatal(n)
	}
}
func (g *voiceGame) tick(at int64) {
	g.clock.Store(at)
	g.on()
	if err := g.Tick(); err != nil {
		g.t.Fatal(err)
	}
	g.check()
}
func (g *voiceGame) begin() string {
	r := localRequest("POST", "/api/mic?state=start&seq="+strconv.Itoa(g.state.Seq), nil)
	r.Header.Set("X-Mic-Page", "tv")
	w := httptest.NewRecorder()
	g.h.ServeHTTP(w, r)
	return w.Header().Get("X-Mic-Clip")
}
func (g *voiceGame) send(id, text string) {
	g.t.Helper()
	g.phrase.Store(text)
	if id == "" || micPost(g.h, "127.0.0.1", "?clip="+id, micWAV(16000)) != 204 {
		g.t.Error("missing capture", id, text)
	}
}
func (g *voiceGame) say(text string) { g.t.Helper(); g.send(g.begin(), text); g.check() }
func (g *voiceGame) leader(id string, price int) {
	g.t.Helper()
	if g.state.HighBidder != id || g.state.HighBid != price {
		g.t.Fatal(g.state.HighBidder, g.state.HighBid, id, price)
	}
}
func (g *voiceGame) restart() *Auction {
	a, err := New(&g.history, g.history, Setup{}, g.clock.Load)
	if err != nil {
		g.t.Fatal(err)
	}
	return a
}

func TestAutomaticVoiceBids(t *testing.T) {
	g := newVoiceGame(t, 1)
	g.act("start", 0)
	g.say("Ben")
	g.leader("ben", 20)
	g.say("Gus")
	g.leader("gus", 25)
	g.say("Ben")
	g.leader("gus", 25)
	g.clock.Add(1600)
	g.say("Gus")
	g.say("Ben and Ivy")
	g.leader("gus", 25)
	if g.mic.id != 2 {
		t.Fatal("expected suggestions", g.mic.id)
	}
	id := g.begin()
	g.act("ask", 40)
	g.send(id, "Nora")
	g.leader("gus", 25)
	g.say("Ivy")
	g.leader("ivy", 40)
	if !g.history[len(g.history)-1].Voice || !bytes.Contains(g.hostJSON(), []byte(`"voice_leader":true`)) {
		t.Fatal("missing voice attribution")
	}
	g.act("undo", 0)
	g.leader("gus", 25)
	if !g.state.Paused || g.begin() != "" {
		t.Fatal("listened while paused")
	}
	g.act("resume", 0)
	g.act("sold", 0)
	g.act("start", 0)
	if g.state.Steal != 1 {
		t.Fatal("expected steal")
	}
	g.act("ask", 80)
	g.say("Gus") // has only 75
	g.leader("", 0)
	g.say("Ben")
	g.leader("ben", 80)
	g.act("toggle_voice_bids", 0)
	g.say("Ivy")
	g.leader("ben", 80)
	if a := g.restart(); !a.state.Manual || !a.state.Paused || a.state.HighBidder != "ben" {
		t.Fatal("mode or bid lost")
	}
}

func (g *voiceGame) final() {
	g.act("start", 0)
	g.act("bid", 20)
	g.tick(g.state.DeadlineMS)
	g.tick(g.state.DeadlineMS)
	g.clock.Store(g.state.DeadlineMS - 200)
}
func TestLastSecondVoice(t *testing.T) {
	g := newVoiceGame(t)
	g.final()
	id := g.begin()
	end := g.state.DeadlineMS
	g.tick(end)
	if g.begin() != "" || g.state.Phase != auction.PhaseGoingTwice {
		t.Fatal("late speech or early sale")
	}
	g.clock.Add(800)
	g.send(id, "Ben")
	g.leader("ben", 25)
	if g.state.DeadlineMS != g.now()+10000 {
		t.Fatal("late bid clock")
	}
	for range 3 {
		g.tick(g.state.DeadlineMS)
	}
	if g.state.Winners[0].Player != "ben" {
		t.Fatal(g.state.Winners)
	}
}
func TestVoiceHoldBounds(t *testing.T) {
	for _, mode := range []string{"dead page", "off", "hang", "restart", "pause"} {
		t.Run(mode, func(t *testing.T) {
			g := newVoiceGame(t)
			g.final()
			end := g.state.DeadlineMS
			id := g.begin()
			done := make(chan struct{})
			if mode == "hang" {
				go func() { defer close(done); g.send(id, "hang") }()
				<-g.entered
			}
			g.tick(end)
			if len(g.state.Winners) != 0 {
				t.Fatal("sold too early")
			}
			switch mode {
			case "restart":
				a := g.restart()
				if !a.state.Paused || a.state.HighBidder != "ivy" || a.mic.clip != nil {
					t.Fatal("bad recovery")
				}
				return
			case "pause":
				g.act("pause", 0)
				g.send(id, "Ben")
				g.leader("ivy", 20)
				return
			case "off":
				micPost(g.h, "127.0.0.1", "?state=off", nil)
			default:
				g.tick(end + 2499)
				if len(g.state.Winners) != 0 {
					t.Fatal("early")
				}
			}
			if mode == "off" {
				if err := g.Tick(); err != nil {
					t.Fatal(err)
				}
			} else {
				g.tick(end + 2500)
			}
			if mode == "hang" {
				close(g.release)
				<-done
			}
			if len(g.state.Winners) != 1 || g.state.Winners[0].Player != "ivy" {
				t.Fatal("sale blocked or changed")
			}
			g.check()
		})
	}
}

func TestMicListeningWindow(t *testing.T) {
	g := newVoiceGame(t)
	g.cues = make(chan voice.Cue, 16)
	g.act("start", 0)
	g.act("bid", 20)
	<-g.cues
	<-g.cues
	for i := 1; i <= 5; i++ {
		g.countdown[i] = "count.wav"
	}
	s := g.subscribeRoom()
	defer s.close()
	<-s.messages
	end := g.state.DeadlineMS + 4000
	for at := end - 10000; at < end; at += 100 {
		g.tick(at)
		if !g.listening() {
			t.Fatal(at)
		}
		for len(s.messages) > 0 {
			if bytes.Contains(<-s.messages, []byte("event: voice")) {
				t.Fatal("countdown masked speech")
			}
		}
	}
	if len(g.cues) > 0 {
		t.Fatal("going calls masked speech")
	}
}
