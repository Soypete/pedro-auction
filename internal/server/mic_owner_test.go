package server

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

func TestMicTabOwnership(t *testing.T) {
	g := newVoiceGame(t)
	g.act("start", 0)
	post := func(page, q string, code int) *httptest.ResponseRecorder {
		t.Helper()
		w := micPage(g.h, "127.0.0.1", page, q, micWAV(16000))
		if w.Code != code {
			t.Fatalf("%s %s: %d", page, q, w.Code)
		}
		return w
	}
	first := g.begin()
	for _, q := range []string{"", "?state=on", "?state=off", "?state=claim", "?state=start", "?clip=" + first} {
		if post("", q, 410).Header().Get("Retry-After") == "" {
			t.Fatal("legacy client still listening")
		}
	}
	if g.mic.clip == nil || g.mic.clip.id != first {
		t.Fatal("old page replaced ticket")
	}
	g.send(first, "daphne")
	g.leader("daphne", 20)
	old := g.begin()
	g.phrase.Store("hang")
	done := make(chan struct{})
	go func() { defer close(done); micPage(g.h, "127.0.0.1", "tv", "?clip="+old, micWAV(16000)) }()
	<-g.entered
	post("second", "?state=claim", 204)
	ticket := post("second", "?state=start&seq="+strconv.Itoa(g.state.Seq), 204).Header().Get("X-Mic-Clip")
	if ticket == "" {
		t.Fatal("stuck behind previous owner")
	}
	for _, q := range []string{"?state=on", "?state=off", "?state=start", "?state=cancel&clip=" + ticket, "?clip=" + ticket} {
		post("tv", q, 409)
	}
	close(g.release)
	<-done
	g.phrase.Store("Ben")
	post("second", "?clip="+ticket, 204)
	g.leader("ben", 25)
	post("second", "?state=off", 204)
	post("second", "?state=on", 410)
	post("tv", "?state=claim", 204)
	g.clock.Add(15001)
	if err := g.Tick(); err != nil {
		t.Fatal(err)
	}
	post("tv", "?state=on", 410)
	post("second", "?state=claim", 204)
	a := g.restart()
	a.mic.client = g.mic.client
	g.h = Handler(a, fstest.MapFS{}, Access{})
	post("second", "?state=on", 410)
	post("tv", "?state=claim", 204)
}

func TestMicBidReasons(t *testing.T) {
	g := newVoiceGame(t)
	g.act("start", 0)
	g.say("Ben")
	g.clock.Add(1600)
	g.say("Ben")
	g.say("Ivy and Gus")
	ticket := g.begin()
	g.act("ask", 105)
	g.send(ticket, "Nora")
	g.say("Gus")
	g.act("toggle_voice_bids", 0)
	g.say("Ivy")
	b, err := os.ReadFile("data/mic.log")
	if err != nil {
		t.Fatal(err)
	}
	for _, reason := range []string{"ben drop=already-leading", "drop=tied", "nora drop=stale", "gus drop=refused-by-rules", "ivy drop=suggestion-only"} {
		if !strings.Contains(string(b), reason) {
			t.Errorf("missing %s in %s", reason, b)
		}
	}
}

func TestRoomAskStream(t *testing.T) {
	g := newVoiceGame(t)
	g.act("start", 0)
	room := g.subscribeRoom()
	defer room.close()
	check := func(ask int) {
		t.Helper()
		select {
		case msg := <-room.messages:
			var s struct {
				Asked int
				Build string `json:"build_id"`
			}
			if json.Unmarshal(bytes.TrimPrefix(msg, []byte("data: ")), &s) != nil || s.Asked != ask || s.Build == "" {
				t.Fatalf("want %d got %+v", ask, s)
			}
		default:
			t.Fatal("missing immediate TV state")
		}
	}
	check(20)
	for _, n := range []int{25, 20, 40} {
		g.act("ask", n)
		check(n)
	}
	g.say("Ben")
	check(45)
	g.act("ask", 60)
	check(60)
	g.say("Gus")
	check(65)
	g.act("undo", 0)
	check(45)
	g.act("resume", 0)
	check(45)
	g.act("sold", 0)
	check(20)
	g.act("start", 0)
	check(20)
}
