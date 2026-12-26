package server

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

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
		if !r.a.SlowLane(text, startedMS, 900) {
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
	if !r.a.SlowLane("Pedro, Nora says", r.now, clipCutMS) {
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
