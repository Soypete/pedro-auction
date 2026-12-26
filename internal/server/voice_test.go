package server

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/auctiontest"
	"github.com/Soypete/pedro-auction/internal/voice"
)

type silentWAV struct{}

func (silentWAV) Generate(_, path string) error {
	b := make([]byte, 8044)
	copy(b, "RIFF")
	copy(b[8:], "WAVEfmt ")
	copy(b[36:], "data")
	for i, v := range map[int]uint32{4: 8036, 16: 16, 20: 65537, 24: 8000, 28: 16000, 32: 1048578, 40: 8000} {
		binary.LittleEndian.PutUint32(b[i:], v)
	}
	return os.WriteFile(path, b, 0600)
}

var lots = []voice.Lot{{Number: 1, Name: "Mystery", Wrapped: true, Clue: "Crunch!"}}
var names = []string{"Nora"}

func clips(t *testing.T) (string, map[string]string) {
	t.Helper()
	c := voice.Cache{Dir: t.TempDir(), Generator: silentWAV{}}
	urls := map[string]string{}
	for _, l := range voice.AllLines(lots, names) {
		if _, err := c.Ensure(l); err != nil {
			t.Fatal(err)
		}
		path, ok := c.Path(l)
		if !ok {
			t.Fatal(l.Key)
		}
		urls[l.Key] = "/audio/" + filepath.Base(path)
	}
	return c.Dir, urls
}

func TestCues(t *testing.T) {
	dir, u := clips(t)
	a := voice.NewAnnouncer(dir, lots, names)
	for _, tc := range []struct {
		kind, phase, group, keys string
		amount                   int
	}{
		{"start", "bidding", "intro", "intro/1", 0},
		{"bid", "", "bid", "name/nora bid/25", 25},
		{"bid", "", "bid", "name/nora", 505},
		{"going_once", "", "call", "going_once/1", 0},
		{"going_once", "", "call", "going_once/2", 0},
		{"going_twice", "", "call", "going_twice/1", 0},
		{"sold", "", "sold", "sold/nora/1", 0},
		{"sold", "", "sold", "sold/nora/2", 0},
		{"unsold", "", "other", "unsold/1", 0},
		{"unsold", "gift", "other", "gift/1", 0},
		{"gift", "", "other", "gift/2", 0},
		{"settle", "payout", "payout", "pot_growing/1", 0},
		{"settle", "payout", "payout", "payout/20", 20},
		{"payout", "making_change", "other", "making_change/1", 0},
		{"settle", "trade", "other", "trade/1 finale/1", 0},
	} {
		m := a.Messages(voice.Cue{Seq: 1, Kind: tc.kind, Entered: tc.phase, Amount: tc.amount, PerPerson: tc.amount, Lot: 1, Player: "nora"})
		var want []string
		for _, key := range strings.Fields(tc.keys) {
			want = append(want, u[key])
		}
		if len(m) != 1 || m[0].Group != tc.group || m[0].Replace != (tc.kind == "bid") || !reflect.DeepEqual(m[0].URLs, want) {
			t.Fatal(tc, m)
		}
	}
}

type memoryLog struct{}

func (memoryLog) Append(...auction.Event) error { return nil }
func testAuction(t *testing.T) *Auction {
	a, err := New(memoryLog{}, nil, Setup{Players: auctiontest.Guests(t), Prizes: []auction.Prize{{Lot: 1, Name: "Mystery", Wrapped: true, Clue: "Crunch!", SecretContents: "PRIVATE_MARKER"}}}, func() int64 { return 100 })
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestRoomVoice(t *testing.T) {
	dir, u := clips(t)
	a := testAuction(t)
	a.EnableVoice(t.Context(), dir)
	s := a.subscribeRoom()
	defer s.close()
	read := func() []byte {
		t.Helper()
		select {
		case data := <-s.messages:
			if bytes.Contains(data, []byte("PRIVATE_MARKER")) {
				t.Fatal("leak")
			}
			return data
		case <-time.After(2 * time.Second):
			t.Fatal("no message")
			return nil
		}
	}
	read()
	check := func(cmd auction.Command, expected ...voice.Message) {
		t.Helper()
		if err := a.Do(cmd); err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(read(), []byte("data: ")) {
			t.Fatal("expected state first")
		}
		for _, want := range expected {
			if !bytes.Equal(read(), frame("event: voice\n", mustJSON(want))) {
				t.Fatal(want)
			}
		}
	}
	check(auction.Command{Action: "start"}, voice.Message{ID: 32, Group: "welcome", URLs: []string{u["welcome/1"]}, Keys: []string{"welcome/1"}})
	check(auction.Command{Action: "bid", Player: "nora", Amount: 25}, voice.Message{ID: 48, Group: "bid", Replace: true, URLs: []string{u["name/nora"], u["bid/25"]}, Keys: []string{"name/nora", "bid/25"}})
	check(auction.Command{Action: "undo"}, voice.Message{ID: 64, Group: "other", Replace: true, URLs: []string{}})
	check(auction.Command{Action: "undo"}, voice.Message{ID: 80, Group: "other", Replace: true, URLs: []string{}})
	check(auction.Command{Action: "start"}, voice.Message{ID: 96, Group: "intro", URLs: []string{u["intro/1"]}, Keys: []string{"intro/1"}})
	newSub := a.subscribeRoom()
	defer newSub.close()
	<-newSub.messages
	a.room.speak(3, json.RawMessage("{}"))
	if len(newSub.messages) != 0 || len(s.messages) != 0 {
		t.Fatal("replayed stale event")
	}
}

func TestFullCueQueue(t *testing.T) {
	a := testAuction(t)
	a.cues = make(chan voice.Cue, 1)
	a.cues <- voice.Cue{}
	done := make(chan error, 1)
	go func() { done <- a.Do(auction.Command{Action: "start"}) }()
	select {
	case err := <-done:
		if err != nil || a.state.Seq != 2 {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("commit waited for speech")
	}
}

func TestAudio(t *testing.T) {
	a := testAuction(t)
	a.voiceDir = t.TempDir()
	h := Handler(a, fstest.MapFS{}, Access{})
	hash := strings.Repeat("a", 64) + ".wav"
	if err := os.WriteFile(filepath.Join(a.voiceDir, hash), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(hash, filepath.Join(a.voiceDir, "b"+hash[1:])); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{hash, "", "foo.wav", hash[1:], "z" + hash[1:], "b" + hash[1:], "c" + hash[1:], hash + ".txt", "%2e%2e/" + hash, "..%2f" + hash, "sub/" + hash} {
		r := localRequest("GET", "/audio/"+name, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if name == hash {
			if w.Code != 200 || w.Body.String() != "test" {
				t.Fatal(w.Code)
			}
		} else if w.Code != 404 {
			t.Fatal(name, w.Code)
		}
	}
}

func TestCountdown(t *testing.T) {
	dir, u := clips(t)
	a := testAuction(t)
	a.EnableVoice(t.Context(), dir)
	now := int64(0)
	a.now = func() int64 { return now }
	a.state.Phase = auction.PhaseBidding
	a.state.CurrentLot = 1
	a.state.HighBidder = "nora"
	a.state.HighBid = 25
	a.state.DeadlineMS = 30000
	s := a.subscribeRoom()
	defer s.close()
	<-s.messages
	for now = 24900; now < 30000; now += 100 {
		if err := a.Tick(); err != nil {
			t.Fatal(err)
		}
		if now%1000 != 0 {
			if len(s.messages) != 0 {
				t.Fatal("extra call", now)
			}
			continue
		}
		n := int((30000 - now) / 1000)
		want := voice.Message{ID: a.state.Seq*16 + 12 - n, Group: "countdown", Replace: true, Moment: a.state.Seq, URLs: []string{u["countdown/"+string(rune('0'+n))]}}
		if len(s.messages) != 1 || !bytes.Equal(<-s.messages, frame("event: voice\n", mustJSON(want))) {
			t.Fatal(now, want)
		}
	}
	if err := a.Tick(); err != nil || a.state.Phase != auction.PhaseGoingOnce {
		t.Fatal(err, a.state.Phase)
	}
}

func TestCountdownSuppressed(t *testing.T) {
	for _, mode := range []string{"pause", "mute", "sold", "bid", "undo"} {
		a := testAuction(t)
		a.countdown[5] = "clip"
		a.state.Phase = auction.PhaseBidding
		a.state.DeadlineMS = 5000
		switch mode {
		case "pause", "undo":
			a.state.Paused = true
		case "mute":
			a.state.Muted = true
		case "sold":
			a.state.Phase = auction.PhaseReady
		case "bid":
			a.state.DeadlineMS = 10000
		}
		s := a.subscribeRoom()
		a.count(0)
		if len(s.messages) != 1 {
			t.Fatal(mode)
		}
		s.close()
	}
}
