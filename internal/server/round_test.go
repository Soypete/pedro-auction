package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Soypete/pedro-auction/internal/auction"
)

// Pi is slow, and the auction changes before he acts.
func TestLateActionsAreRefused(t *testing.T) {
	do := func(action string) auction.Command { return auction.Command{Action: action} }
	bid := func(who string, amount int) auction.Command {
		return auction.Command{Action: "bid", Player: who, Amount: amount}
	}
	paused := slices.Concat(openBen, []auction.Command{do("pause")})
	for _, c := range []struct {
		name  string
		setup []auction.Command
		text  string
		since []auction.Command // what happens while he thinks
		late  auction.Command
		runs  bool
	}{
		{"bid on the next item", openBen, "Nora 45", []auction.Command{do("sold"), do("start")}, bid("nora", 45), false},
		{"resume after a pause", openBen, "resume the clock", []auction.Command{do("pause")}, do("resume"), false},
		{"resume after resume and pause", paused, "resume the clock", []auction.Command{do("resume"), do("pause")}, do("resume"), false},
		{"start after a sale", nil, "start", append(slices.Clone(openBen), do("sold")), do("start"), false},
		{"undo after an undo", append(slices.Clone(openBen), bid("ivy", 45)), "undo", []auction.Command{do("undo")}, do("undo"), false},
		{"undo of a newer bid", openBen, "undo", []auction.Command{bid("ivy", 45)}, do("undo"), false},
		{"skip with a new bid", []auction.Command{do("start")}, "nobody wants it, skip it", []auction.Command{bid("ivy", 20)}, do("skip"), false},
		{"sale of a newer bid", openBen, "sold", []auction.Command{bid("ivy", 45)}, do("sold"), false},
		{"mute on the next item", openBen, "mute", []auction.Command{do("sold"), do("start")}, do("mute"), false},
		{"bid over a newer bid", openBen, "Nora 50", []auction.Command{bid("ivy", 45)}, bid("nora", 50), true},
		{"pause after a newer bid", openBen, "pause", []auction.Command{bid("ivy", 45)}, do("pause"), true},
		{"mute after a mute", openBen, "Nora 45", []auction.Command{do("mute")}, bid("nora", 45), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newPedro(t)
			r.act(c.setup...)
			var seq int
			var got error
			v := r.ask(c.text, func(string) (string, error) {
				r.act(c.since...)
				seq = r.a.state.Seq
				got = r.a.PedroDo(r.Context(), piToken, c.late)
				return "", nil
			})
			if c.runs {
				if got != nil || r.a.state.Seq != seq+1 {
					t.Fatalf("refused: %v", got)
				}
				return
			}
			if code(got) != codeNotNow || r.a.state.Seq != seq || v.Card != nil || !strings.Contains(v.Answer, "moved on") {
				t.Fatalf("got %v, %+v", got, v)
			}
		})
	}
}

// The auction also moves on while Kei is asked.
func TestLateAnswerFromKei(t *testing.T) {
	r := newPedro(t)
	r.act(openBen...)
	r.a.pedro.Gate = gateFunc(func(string) error {
		r.act(auction.Command{Action: "sold"}, auction.Command{Action: "start"})
		return nil
	})
	var got error
	r.ask("Nora 45", func(string) (string, error) {
		got = r.a.PedroDo(r.Context(), piToken, auction.Command{Action: "bid", Player: "nora", Amount: 45})
		return "", nil
	})
	if got == nil || r.a.state.HighBid != 0 {
		t.Fatalf("%v, leader %s", got, r.a.state.HighBidder)
	}
}

// Several actions in one request do not get in each other's way.
func TestHisOwnActionsDoNotOutdateARequest(t *testing.T) {
	r := newPedro(t)
	r.act(openBen...)
	r.ask("Nora 45, then pause, then mute", func(string) (string, error) {
		for _, c := range []auction.Command{{Action: "bid", Player: "nora", Amount: 45}, {Action: "pause"}, {Action: "mute"}} {
			if err := r.a.PedroDo(r.Context(), piToken, c); err != nil {
				t.Error(c.Action, err)
			}
		}
		return "", nil
	})
}

// The words themselves can be late: they began before the item was sold.
func TestWordsFromBeforeTheChange(t *testing.T) {
	late := func(text string, startedMS int64, r *pedroRig) (err error) {
		r.pi.do = func(string) (string, error) {
			err = r.a.PedroDo(r.Context(), piToken, auction.Command{Action: "bid", Player: "nora", Amount: 45})
			return "", nil
		}
		if !r.hears(text, startedMS, 900) {
			t.Fatal("not taken")
		}
		r.settle()
		return err
	}
	r := newPedro(t)
	r.act(openBen...)
	began := r.now
	r.now += 500
	r.act(auction.Command{Action: "sold"}, auction.Command{Action: "start"})
	if late("Pedro, Nora 45", began, r) == nil {
		t.Fatal("a call for item 1 became a bid on item 2")
	}
	// Half a request belongs to the item it began in.
	r = newPedro(t)
	r.act(openBen...)
	if !r.hears("Pedro, Nora says", r.now, clipCutMS) {
		t.Fatal("not taken")
	}
	r.now += 500
	r.act(auction.Command{Action: "sold"}, auction.Command{Action: "start"})
	if late("45", r.now, r) == nil {
		t.Fatal("half a call for item 1 became a bid on item 2")
	}
}

// An answer is spoken only if the state shows it, and still does when its clip is
// played. The phone has it in any case.
func TestAnswersAreCheckedBeforeTheyAreSpoken(t *testing.T) {
	r := newPedro(t)
	r.a.voiceDir, r.a.tts = t.TempDir(), instantVoice{}
	r.act(openBen...)
	r.a.state.Pot = 40
	for answer, public := range map[string]bool{"Ivy leads with $80.": false, "ivy leads with $40.": false, "Ben leads with $45.": false, "Ben leads with $40.": true} {
		v := r.ask("who leads", func(string) (string, error) { return answer, nil })
		if v.Answer != answer || v.Private == public {
			t.Errorf("%q: %+v", answer, v)
		}
	}
	r.a.mu.Lock()
	r.a.pedro.speech = speech{url: "/audio/x.wav", line: "Ben leads with $40.", untilMS: r.now + 60000}
	r.a.mu.Unlock()
	r.act(auction.Command{Action: "bid", Player: "ivy", Amount: 45})
	room := r.a.subscribeRoom()
	defer room.close()
	r.now += quietMS
	r.a.Tick()
	for len(room.messages) > 0 {
		if m := string(<-room.messages); strings.Contains(m, "/audio/x.wav") {
			t.Fatal("an answer was spoken after it had stopped being true")
		}
	}
}

func TestLogsKeepNoWordsOfAGuest(t *testing.T) {
	const words = "my secret is 555 1234"
	r := newShow(t, auctioneer)
	r.act(openBen...)
	r.sayAndDo(words, auction.Command{Action: "bid", Player: words, From: words, Amount: 45}, auction.Command{Action: words})
	b, _ := json.Marshal(r.log)
	if len(r.log) == 0 || strings.Contains(string(b), "secret") || !strings.Contains(string(b), `"player":"unknown"`) || !strings.Contains(string(b), `"tool":"unknown"`) {
		t.Fatalf("%s", b)
	}
	for raw, want := range map[string]string{
		`{"player":"ben","amount":45}`:                        `"bid" {"amount":45,"player":"ben"}`,
		`{"player":"` + words + `","amount":"` + words + `"}`: `"bid" {"player":"unknown"}`,
		`{"` + words + `":1,"note":"` + words + `"}`:          `"bid" null`,
		`"` + words + `"`:                                     `"bid" null`,
	} {
		tool, args := r.a.KnownCall("bid", json.RawMessage(raw))
		b, _ := json.Marshal(args)
		if got := `"` + tool + `" ` + string(b); got != want {
			t.Errorf("%s: %s, want %s", raw, got, want)
		}
	}
}

func (r *showRig) sayAndDo(text string, cs ...auction.Command) {
	r.Helper()
	for _, c := range cs {
		r.pi.mu.Lock()
		r.pi.say = func(string) (string, string) { r.a.PedroDo(context.Background(), piToken, c); return "", "" }
		r.pi.mu.Unlock()
		if err := r.a.AskPedro(text); err != nil {
			r.Fatal(err)
		}
		r.settle()
	}
}

// Every tool Pi is given is one the log knows.
func TestLogKnowsEveryTool(t *testing.T) {
	b, err := os.ReadFile("../../pi/tools.json")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range regexp.MustCompile(`(?m)^  \{"name": "(\w+)"`).FindAllStringSubmatch(string(b), -1) {
		names = append(names, m[1])
	}
	known := slices.Sorted(slices.Values(piTools))
	if slices.Sort(names); !slices.Equal(names, known) {
		t.Fatalf("tools.json has %v, the log knows %v", names, known)
	}
}

// The host can stop the auction that runs by itself, also before Pi has come up.
func TestPhoneCanStopTheShowWithoutPi(t *testing.T) {
	r := newShow(t, auctioneer)
	r.pi.down, r.a.pedro.started = true, false
	r.act(auction.Command{Action: "start"})
	if v := r.view(); v.Show != "alone" || v.Ready {
		t.Fatalf("%+v", v)
	}
	if err := r.a.SetShow(false); err != nil || !r.a.state.Paused {
		t.Fatal(err)
	}
}

// micRig hears through the real microphone route. While the speech server is still
// writing down the words, during happens.
type micRig struct {
	*showRig
	h      http.Handler
	words  string
	during func()
}

func newMicRig(t *testing.T) *micRig {
	m := &micRig{showRig: newShow(t, auctioneer)}
	stt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if m.during != nil {
			m.during()
		}
		w.Write(mustJSON(map[string]string{"text": m.words}))
	}))
	t.Cleanup(stt.Close)
	if err := m.a.EnableMic(stt.URL, ""); err != nil {
		t.Fatal(err)
	}
	m.h = Handler(m.a, fstest.MapFS{}, Access{})
	m.post("?state=claim", nil)
	return m
}

func (m *micRig) post(query string, body []byte) http.Header {
	m.Helper()
	req := localRequest("POST", "/api/mic"+query, bytes.NewReader(body))
	req.Header.Set("Content-Type", "audio/wav")
	req.Header.Set("X-Mic-Page", "tv")
	w := httptest.NewRecorder()
	m.h.ServeHTTP(w, req)
	if w.Code >= 400 {
		m.Fatal(query, w.Code)
	}
	return w.Header()
}

// says records words of 900 ms, or longer, and sends them the way the page does.
func (m *micRig) says(words string, ms int, during func()) {
	m.Helper()
	m.a.mu.Lock()
	seq, window := m.a.state.Seq, m.a.pedro.window != nil
	m.a.mu.Unlock()
	m.words, m.during = words, during
	defer func() { m.during = nil }()
	if window {
		m.now += int64(ms) + 500 // the page cuts off the silence
		m.post(fmt.Sprintf("?pedro=1&ago=%d", ms+500), clip(ms))
	} else {
		id := m.post(fmt.Sprintf("?state=start&seq=%d", seq), nil).Get("X-Mic-Clip")
		m.now += int64(ms) + 500
		m.post("?clip="+id, clip(ms))
	}
	m.settle()
}

func (m *micRig) does(c auction.Command) *error {
	var err error
	m.pi.mu.Lock()
	m.pi.say = func(string) (string, string) {
		err = m.a.PedroDo(context.Background(), piToken, c)
		return "", ""
	}
	m.pi.mu.Unlock()
	return &err
}

// What is said counts for the auction as it was when the recording began, also if
// it changes while the words are written down.
func TestCommandsCountFromTheRecording(t *testing.T) {
	ivy45 := auction.Command{Action: "bid", Player: "ivy", Amount: 45}
	undo := auction.Command{Action: "undo"}
	late := func(t *testing.T, m *micRig, err *error) {
		t.Helper()
		if code(*err) != codeNotNow || m.a.state.HighBid != 45 {
			t.Fatalf("%v, bid $%d", *err, m.a.state.HighBid)
		}
	}
	t.Run("undo of a newer bid", func(t *testing.T) {
		m := newMicRig(t)
		m.act(openBen...)
		err := m.does(undo)
		m.says("Pedro, undo", 900, func() { m.act(ivy45) })
		late(t, m, err)
	})
	t.Run("undo of a newer bid, after the button", func(t *testing.T) {
		m := newMicRig(t)
		m.act(openBen...)
		m.now += 1000
		if err := m.a.OpenPedro(); err != nil {
			t.Fatal(err)
		}
		m.now += 1000
		err := m.does(undo)
		m.says("undo", 900, func() { m.act(ivy45) })
		late(t, m, err)
	})
	t.Run("a bid between the words and the clip", func(t *testing.T) {
		m := newMicRig(t)
		m.act(openBen...)
		m.now += 1000
		if err := m.a.OpenPedro(); err != nil {
			t.Fatal(err)
		}
		m.now += 2100 // the words began 1.4 s ago, and the bid came 1 s ago
		m.a.mu.Lock()
		at := m.now
		m.a.mu.Unlock()
		m.now = at - 1000
		m.act(ivy45)
		m.now = at
		err := m.does(undo)
		m.words = "undo"
		m.post("?pedro=1&ago=1400", clip(500))
		m.settle()
		late(t, m, err)
	})
	t.Run("undo in two halves", func(t *testing.T) {
		m := newMicRig(t)
		m.act(openBen...)
		err := m.does(undo)
		m.says("Pedro, please", clipCutMS, func() { m.act(ivy45) })
		m.says("undo that", 900, nil)
		late(t, m, err)
	})
	t.Run("undo in time", func(t *testing.T) {
		m := newMicRig(t)
		m.act(openBen...)
		m.act(ivy45)
		err := m.does(undo)
		m.says("Pedro, undo", 900, nil)
		if *err != nil || m.a.state.HighBid != 40 {
			t.Fatalf("%v, bid $%d", *err, m.a.state.HighBid)
		}
	})
	t.Run("go on after Stop Pedro", func(t *testing.T) {
		m := newMicRig(t)
		m.act(openBen...)
		m.says("Pedro, go on", 900, func() { m.a.SetShow(false) })
		if v := m.view(); v.Show != "off" || !m.a.state.Paused || !strings.Contains(v.Note, "moved on") {
			t.Fatalf("%+v, paused %v", v, m.a.state.Paused)
		}
		if m.a.SetShow(true); m.a.state.Paused {
			t.Fatal("the button must work")
		}
	})
	t.Run("go on after a pause", func(t *testing.T) {
		m := newMicRig(t)
		m.act(openBen...)
		m.says("Pedro, go on", 900, func() { m.act(auction.Command{Action: "pause"}) })
		if !m.a.state.Paused {
			t.Fatal("the clock runs again")
		}
	})
	t.Run("stop after the button", func(t *testing.T) {
		m := newMicRig(t)
		m.act(openBen...)
		m.says("Pedro, stop", 900, func() { m.a.SetShow(false); m.a.SetShow(true) })
		if m.view().Show == "off" {
			t.Fatal("old words turned him off again")
		}
	})
	t.Run("stop whatever happens", func(t *testing.T) {
		m := newMicRig(t)
		m.act(openBen...)
		m.says("Pedro, stop", 900, func() { m.act(auction.Command{Action: "sold"}) })
		if m.view().Show != "off" {
			t.Fatal("he goes on")
		}
	})
	for _, change := range []string{"", "stop", "undo"} {
		t.Run("start, then "+change, func(t *testing.T) {
			m := newMicRig(t)
			m.act(openBen...)
			m.act(auction.Command{Action: "sold"})
			m.a.SetShow(false)
			m.a.SetShow(true)
			m.now += 3100
			m.says("next", 600, func() {
				switch change {
				case "stop":
					m.a.SetShow(false)
				case "undo":
					m.act(undo)
				}
			})
			if started := m.lot() == 2; started != (change == "") {
				t.Fatalf("item 2 started: %v", started)
			}
		})
	}
}

// A switch that somebody used in the meantime stays as it is.
func TestLateSwitchesAreRefused(t *testing.T) {
	for _, c := range []struct {
		pi, host auction.Command
		runs     bool
	}{
		{auction.Command{Action: "unmute"}, auction.Command{Action: "mute"}, false},
		{auction.Command{Action: "toggle_voice_bids"}, auction.Command{Action: "toggle_voice_bids"}, false},
		{auction.Command{Action: "toggle_effects"}, auction.Command{Action: "toggle_effects"}, false},
		{auction.Command{Action: "ask", Amount: 50}, auction.Command{Action: "ask", Amount: 70}, false},
		{auction.Command{Action: "ask", Amount: 50}, auction.Command{Action: "bid", Player: "ivy", Amount: 45}, false},
		{auction.Command{Action: "toggle_effects"}, auction.Command{Action: "mute"}, true},
	} {
		r := newPedro(t)
		r.act(openBen...)
		var got error
		r.ask("50 please", func(string) (string, error) {
			r.act(c.host)
			got = r.a.PedroDo(r.Context(), piToken, c.pi)
			return "", nil
		})
		if (got == nil) != c.runs {
			t.Errorf("%s after the host's %s: %v", c.pi.Action, c.host.Action, got)
		}
	}
}

// The asked price can change without an event, between a line and its playback.
func TestLinesFollowTheAskedPrice(t *testing.T) {
	r := newPedro(t)
	r.a.voiceDir, r.a.tts = t.TempDir(), instantVoice{}
	r.act(openBen...)
	room := r.a.subscribeRoom()
	defer room.close()
	played := func(line string, ask int) bool {
		r.a.mu.Lock()
		r.a.pedro.speech = speech{url: "/audio/x.wav", line: line, untilMS: r.now + 60000}
		r.a.mu.Unlock()
		if ask != 0 {
			r.act(auction.Command{Action: "ask", Amount: ask})
		}
		for len(room.messages) > 0 {
			<-room.messages
		}
		r.now += quietMS
		r.a.Tick()
		for len(room.messages) > 0 {
			if strings.Contains(string(<-room.messages), "/audio/x.wav") {
				return true
			}
		}
		return false
	}
	if !played("The next bid is $45.", 0) {
		t.Fatal("a true line was dropped")
	}
	if played("The next bid is $45.", 70) {
		t.Fatal("he asks for $45 while the host asks for $70")
	}
	if !played("The next bid is $70.", 0) {
		t.Fatal("the asked price was dropped")
	}

	// The show's own line, with its clip still in the making.
	s := newShow(t, auctioneer)
	s.act(openBen...)
	s.act(auction.Command{Action: "ask", Amount: 60})
	s.a.mu.Lock()
	defer s.a.mu.Unlock()
	f, words, _ := s.a.moment(momentBid)
	if f.Ask != 60 || !strings.Contains(words, "$60") {
		t.Fatalf("Pi is told %q", words)
	}
	turn := &turn{request: &request{moment: momentBid, begun: s.now}, facts: f, seq: s.a.state.Seq}
	said := func(line string) bool {
		n := len(s.log)
		s.a.say(turn, spokenLine{line, "/audio/x.wav", 1000})
		return slices.ContainsFunc(s.log[n:], func(d Decision) bool { return d.Decision == allowed && d.Said == line })
	}
	if !said("Who will give me $60?") {
		t.Fatal("a true line was dropped")
	}
	if err := s.a.setAsk(70); err != nil {
		t.Fatal(err)
	}
	if said("Who will give me $60?") || !said("Who will give me $70?") {
		t.Fatal("the line does not follow the asked price")
	}
}

// Every line about how things stand carries its moment, and a new asked price is a
// new moment for the TV although it is no event.
func TestSpokenLinesCarryTheirMoment(t *testing.T) {
	s := newShow(t, auctioneer)
	s.act(openBen...)
	got := func() (moments, lines []int) {
		for len(s.room.messages) > 0 {
			raw := string(<-s.room.messages)
			var m struct{ Moment int }
			if err := json.Unmarshal([]byte(raw[strings.Index(raw, "data: ")+6:]), &m); err != nil {
				t.Fatal(err)
			}
			if strings.HasPrefix(raw, "event: voice") {
				lines = append(lines, m.Moment)
			} else if strings.HasPrefix(raw, "data: ") {
				moments = append(moments, m.Moment)
			}
		}
		return moments, lines
	}
	moments, _ := got()
	now := moments[len(moments)-1]
	s.a.mu.Lock()
	f, _, _ := s.a.moment(momentBid)
	turn := &turn{request: &request{moment: momentBid, begun: s.now}, facts: f, seq: s.a.state.Seq}
	s.a.say(turn, spokenLine{"Who will give me $45?", "/audio/x.wav", 1000})
	s.a.timed("banter", "/audio/y.wav", 6)
	s.a.mu.Unlock()
	if _, lines := got(); !slices.Equal(lines, []int{now, now}) {
		t.Fatalf("lines of %v at moment %d", lines, now)
	}
	seq := s.a.state.Seq
	s.act(auction.Command{Action: "ask", Amount: 50})
	if moments, _ := got(); s.a.state.Seq != seq || len(moments) == 0 || moments[len(moments)-1] <= now {
		t.Fatalf("moments %v after %d", moments, now)
	}
	if s.a.show.lineEnd > s.now {
		t.Fatal("the show waits for a line that was cut off")
	}
}

// A sale cuts off a long introduction. The next item must not wait for its end.
func TestNoWaitForLinesThatWereCutOff(t *testing.T) {
	s := newShow(t, auctioneer)
	s.act(openBen...)
	s.a.mu.Lock()
	s.a.show.lineEnd = s.now + 25000 // three long sentences
	s.a.mu.Unlock()
	s.act(auction.Command{Action: "sold"})
	s.pass(afterSaleMS + 4000)
	if s.lot() != 2 {
		t.Fatal("item 2 waits for an introduction that nobody hears")
	}
}

// The first request can come before anything has happened in the auction.
func TestFirstWordsCount(t *testing.T) {
	m := newMicRig(t)
	m.now += 5000
	if err := m.a.OpenPedro(); err != nil {
		t.Fatal(err)
	}
	m.now += 1000
	err := m.does(auction.Command{Action: "start"})
	m.says("start", 900, nil)
	if *err != nil || m.lot() != 1 {
		t.Fatalf("%v, item %d", *err, m.lot())
	}
}
