package listen

import (
	"os"
	"strings"
	"testing"

	"github.com/Soypete/pedro-auction/internal/auctiontest"
)

// testdata/wake.tsv has what speech-to-text wrote for computer voices, loud and
// quiet: "wake" for natural voices calling Pedro, "robot" for four old ones,
// "chat" for talk that is not for him, and "name" for the 29 players.
func TestWakeOnMeasuredTranscripts(t *testing.T) {
	r := roster(t, auctiontest.Players(t))
	raw, err := os.ReadFile("testdata/wake.tsv")
	if err != nil {
		t.Fatal(err)
	}
	right, missed, robot, robotMissed := 0, 0, 0, 0
	for line := range strings.Lines(string(raw)) {
		kind, text, _ := strings.Cut(strings.TrimSpace(line), "\t")
		_, woke := Wake(text)
		switch kind {
		case "wake":
			if woke {
				right++
			} else {
				missed++
				t.Errorf("missed %q", text)
			}
		case "robot":
			robot++
			if !woke {
				robotMissed++
			}
		case "name":
			if woke {
				t.Errorf("the player name %q wakes Pedro", text)
			}
		case "chat":
			// One voice's "Petra" was written as "Pedro", which nothing can tell apart.
			if woke && text != "Pedro loves chocolate." {
				t.Errorf("false wake on %q", text)
			}
		}
		if woke && len(r.Names(text)) > 0 {
			t.Errorf("%q would also be a bid", text)
		}
	}
	t.Logf("different transcripts: natural voices %d right, %d missed; old robot voices %d missed of %d", right, missed, robotMissed, robot)
}

func TestWakeAndNamesNeverMeet(t *testing.T) {
	r := roster(t, auctiontest.Players(t))
	names := []string{}
	for _, p := range auctiontest.Players(t) {
		names = append(append(names, p.Name), p.SoundsLike...)
	}
	for _, name := range names {
		if _, ok := Wake(name); ok {
			t.Errorf("%s wakes Pedro", name)
		}
		for w := range wakeWords {
			if edits(w, strings.ToLower(name)) <= 1 {
				t.Errorf("%s is too close to %s", w, name)
			}
			for _, call := range []string{w, "hey " + w, w + " " + name, w + " " + name + " 45"} {
				if ids := r.Names(call); len(ids) > 0 {
					t.Errorf("%q bids for %v", call, ids)
				}
				if _, ok := Wake(call); !ok {
					t.Errorf("%q does not wake", call)
				}
			}
		}
	}
	for text, want := range map[string]bool{"Pedro": true, "Hey, Pedro!": true, "okay pedro": true, "Pedro undo": false} {
		if alone, ok := Wake(text); !ok || alone != want {
			t.Errorf("%q: alone %v, %v", text, alone, ok)
		}
	}
	for _, text := range []string{"", "hey", "I asked Pedro", "hey you Pedro", "Peter", "Petra", "pretty", "pedestrian"} {
		if _, ok := Wake(text); ok {
			t.Errorf("%q wakes Pedro", text)
		}
	}
}

func TestRunShow(t *testing.T) {
	for text, want := range map[string][2]bool{
		"Pedro, stop.": {true, false}, "Pedro stop talking": {true, false}, "Pedro, go on!": {false, true},
		"stop": {}, "Pedro": {}, "Pedro, stop the clock and sell it to Ben": {}, "Pedro, who is winning?": {}, "": {},
	} {
		if stop, resume := RunShow(text); stop != want[0] || resume != want[1] {
			t.Errorf("%q: stop %v, go on %v", text, stop, resume)
		}
	}
}
