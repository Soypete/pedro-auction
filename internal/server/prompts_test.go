package server

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/listen"
	"github.com/Soypete/pedro-auction/internal/voice"
)

func promptGame(t *testing.T, steals ...int) (*voiceGame, func(int64, string)) {
	g := newVoiceGame(t, steals...)
	dir, _ := clips(t)
	ann := voice.NewAnnouncer(dir, lots, names)
	g.initPrompts(ann.Prompts())
	s := g.subscribeRoom()
	t.Cleanup(s.close)
	return g, func(at int64, want string) {
		t.Helper()
		g.tick(at)
		var found []string
		for len(s.messages) > 0 {
			msg := <-s.messages
			if !bytes.Contains(msg, []byte(`"group":"prompt"`)) {
				continue
			}
			for group, urls := range g.prompts.clips {
				for i, url := range urls {
					if bytes.Contains(msg, []byte(url)) {
						found = append(found, group+string(rune('1'+i)))
					}
				}
			}
		}
		if want == "" && len(found) == 0 {
			return
		}
		if len(found) != 1 || found[0] != want {
			t.Fatalf("at %d got %v want %s", at, found, want)
		}
	}
}

func TestReminderSchedule(t *testing.T) {
	g, at := promptGame(t)
	at(4999, "")
	at(5000, "first1")
	at(34999, "")
	at(35000, "first2")
	at(94999, "")
	at(95000, "first1")
	g.act("start", 0)
	at(102999, "")
	at(103000, "name1")
	at(104000, "")
	g.act("bid", 20)
	g.act("sold", 0)
	at(111499, "")
	at(111500, "next1")
	at(141500, "next2")
	at(201500, "next3")
	g.act("start", 0)
	g.act("bid", 20)
	at(209500, "")
}

func TestStealPromptWaitsForQuiet(t *testing.T) {
	g, at := promptGame(t, 1)
	g.act("start", 0)
	g.act("bid", 20)
	g.act("sold", 0)
	at(6000, "")
	g.quiet(g.state.Seq)
	at(9999, "")
	at(10000, "steal1")
	g.act("start", 0)
	at(18000, "")
}

func TestPromptGates(t *testing.T) {
	g, at := promptGame(t)
	g.act("mute", 0)
	at(5000, "")
	g.act("unmute", 0)
	g.act("toggle_voice_bids", 0)
	at(6000, "")
	g.act("toggle_voice_bids", 0)
	g.begin()
	at(7000, "")
	g.act("start", 0)
	g.act("pause", 0)
	at(16000, "")
	g.act("resume", 0)
	g.state.DeadlineMS = 26000
	at(16000, "")
	g.state.Phase = auction.PhasePayout
	g.schedulePrompt(auction.PhaseReady, auction.Event{TimeMS: 16000})
	at(23500, "payout1")
	g.state.Phase = auction.PhaseMakingChange
	g.schedulePrompt(auction.PhasePayout, auction.Event{TimeMS: 23500})
	at(33500, "")
	g.initPrompts(nil)
	at(60000, "")
}

func TestPromptCancelledBySpeechOrTap(t *testing.T) {
	for _, speech := range []bool{true, false} {
		g, at := promptGame(t)
		at(5000, "first1")
		s := g.subscribeRoom()
		<-s.messages
		if speech {
			g.begin()
		} else {
			g.act("toggle_banter", 0)
		}
		if len(s.messages) == 0 || !bytes.HasPrefix(<-s.messages, []byte("data: ")) {
			t.Fatal("no cancellation")
		}
		s.close()
	}
}

func TestPromptWordsAreNotCommands(t *testing.T) {
	g, _ := promptGame(t)
	count := 0
	for _, l := range voice.AllLines(nil, nil) {
		if !strings.HasPrefix(l.Key, "prompt/") {
			continue
		}
		count++
		for _, steal := range []bool{false, true} {
			if ok, _ := listen.Start(l.Text, 1, steal); ok {
				t.Fatal(l.Key)
			}
		}
		if len(g.roster.Names(l.Text)) != 0 {
			t.Fatal(l.Key)
		}
	}
	if count != 11 {
		t.Fatal(count)
	}
}
