package server

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/banter"
)

type fakePool struct {
	current, next banter.PublicState
	secrets       []string
	off, ready    bool
	takes         int
	holds         []bool
}

func (f *fakePool) Update(c, n banter.PublicState, secret []string) {
	f.current, f.next, f.secrets, f.off = c, n, secret, false
}
func (f *fakePool) Hold(on bool) { f.holds = append(f.holds, on) }
func (f *fakePool) Disable()     { f.off = true }
func (f *fakePool) Take(lot int) (string, bool) {
	f.takes++
	return "/tmp/" + strings.Repeat("a", 64) + ".wav", f.ready && lot == f.current.LotNumber
}

func TestBanterWindows(t *testing.T) {
	a := testAuction(t)
	f := &fakePool{}
	a.live = commentary{pool: f, on: true, played: map[int]int{}}
	a.state.Prizes = append(a.state.Prizes, auction.Prize{Lot: 2, Name: "Next", Wrapped: true, SecretContents: "hidden"}, auction.Prize{Lot: 3, Wrapped: true, SecretContents: "revealed"})
	a.state.Queue = append(a.state.Queue, 2)
	a.state.Winners = []auction.Winner{{Lot: 3}}
	now := int64(0)
	a.now = func() int64 { return now }
	if err := a.Do(auction.Command{Action: "start"}); err != nil {
		t.Fatal(err)
	}
	if f.current.LotName != "Mystery" || f.next.LotName != "Next" || !slices.Equal(f.secrets, []string{"PRIVATE_MARKER", "hidden"}) {
		t.Fatal(f)
	}
	tick := func(at int64) {
		t.Helper()
		now = at
		if err := a.Tick(); err != nil {
			t.Fatal(err)
		}
	}
	tick(5999)
	if f.takes != 0 {
		t.Fatal("too early")
	}
	tick(6000)
	if f.takes != 1 || a.live.played[1] != 0 {
		t.Fatal("missing audio counted")
	}
	if err := a.Do(auction.Command{Action: "bid", Player: "nora", Amount: 25}); err != nil {
		t.Fatal(err)
	}
	f.ready = true
	s := a.subscribeRoom()
	defer s.close()
	<-s.messages
	tick(11999)
	if f.takes != 1 {
		t.Fatal("ignored recent bid")
	}
	a.state.Paused = true
	tick(12000)
	a.state.Paused = false
	a.state.Muted = true
	tick(12000)
	a.state.Muted = false
	if f.takes != 1 {
		t.Fatal("paused or muted")
	}
	tick(12000)
	if len(s.messages) != 1 {
		t.Fatal("missing cheer")
	}
	msg := <-s.messages
	if !bytes.Contains(msg, []byte(`"group":"banter"`)) || bytes.Contains(msg, []byte("PRIVATE")) {
		t.Fatal(string(msg))
	}
	tick(16000)
	tick(18000)
	if f.takes != 2 {
		t.Fatal("too soon or too late")
	}
	a.state.DeadlineMS = 32000
	tick(18000)
	a.state.DeadlineMS = 50000
	tick(24000)
	if f.takes != 3 || a.live.played[1] != 2 {
		t.Fatal("lot limit", f.takes)
	}
}

func TestBanterHostSwitch(t *testing.T) {
	a := testAuction(t)
	a.EnableBanter(t.Context(), banter.Model{})
	h := Handler(a, fstest.MapFS{}, Access{})
	check := func(want bool) {
		t.Helper()
		var state map[string]any
		if err := json.Unmarshal(a.hostJSON(), &state); err != nil || state["banter_on"] != want || bytes.Contains(a.roomJSON(), []byte("banter_on")) {
			t.Fatal(state)
		}
	}
	check(false)
	f := &fakePool{}
	a.live = commentary{pool: f, on: true, played: map[int]int{}}
	check(true)
	seq := a.state.Seq
	for _, want := range []bool{false, true} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, localRequest("POST", "/api/host/action", strings.NewReader(`{"action":"toggle_banter"}`)))
		if w.Code != 200 || a.state.Seq != seq || f.off == want {
			t.Fatal(w.Code, a.state.Seq, f.off)
		}
		check(want)
	}
}
