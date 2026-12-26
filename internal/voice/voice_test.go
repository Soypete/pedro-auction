package voice

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fake func(string, string) error

func (f fake) Generate(text, out string) error { return f(text, out) }

func wav(frames int) []byte {
	b := make([]byte, 44+frames*2)
	copy(b, "RIFF")
	copy(b[8:], "WAVEfmt ")
	copy(b[36:], "data")
	for i, v := range map[int]int{4: len(b) - 8, 16: 16, 20: 1, 22: 1, 24: 8000, 28: 16000, 32: 2, 34: 16, 40: frames * 2} {
		if i == 20 || i == 22 || i == 32 || i == 34 {
			binary.LittleEndian.PutUint16(b[i:], uint16(v))
		} else {
			binary.LittleEndian.PutUint32(b[i:], uint32(v))
		}
	}
	return b
}

func TestCatalogAndReuse(t *testing.T) {
	lots := []Lot{{7, "Box", true, "Crunch!"}, {8, "Pop", false, "Fizz!"}}
	lines := func() []Line { return AllLines(lots, []string{"Nora", "Ben"}) }
	keys := map[string]string{}
	for _, l := range lines() {
		if keys[l.Key] != "" || l.Text == "" {
			t.Fatal(l)
		}
		keys[l.Key] = l.Text
	}
	for i := 5; i <= 500; i += 5 {
		s := keys[fmt.Sprintf("bid/%d", i)]
		if !strings.HasSuffix(s, " dollars!") || strings.ContainsAny(s, "0123456789$") {
			t.Fatal(i, s)
		}
	}
	for k, want := range map[string]string{"bid/25": "twenty-five dollars!", "bid/105": "one hundred five dollars!", "bid/500": "five hundred dollars!", "intro/7": "Mystery time! Box! Crunch!"} {
		if keys[k] != want {
			t.Fatal(k, keys[k])
		}
	}
	calls := 0
	c := Cache{t.TempDir(), fake(func(_, out string) error {
		calls++
		return os.WriteFile(out, wav(2400), 0600)
	})}
	for pass, want := range []int{len(keys), 0, 1} {
		if pass == 2 {
			lots[0].Clue = "Snap!"
		}
		calls = 0
		for _, l := range lines() {
			fresh, err := c.Ensure(l)
			if err != nil || fresh != (pass == 0 || pass == 2 && l.Key == "intro/7") {
				t.Fatal(l, err)
			}
			p, ok := c.Path(l)
			if !ok {
				t.Fatal(l)
			}
			if l.Key == "bid/25" && filepath.Base(p) != "a8b70fb5bc5a651aa7d0afb6d29e35b47d6fd19ac14cc5885acfec9c56348b51.wav" {
				t.Fatal(p)
			}
		}
		if calls != want {
			t.Fatal(calls, want)
		}
	}
}

func TestFailures(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, gen := range []Generator{nil, LlamaTTS{}, fake(func(_, out string) error {
		if err := os.WriteFile(out, wav(8000), 0600); err != nil {
			return err
		}
		return errors.New("failed after write")
	}), fake(func(_, out string) error { return os.WriteFile(out, []byte("broken"), 0600) })} {
		c := Cache{t.TempDir(), gen}
		l := Line{"name/ben", "Ben!"}
		if _, err := c.Ensure(l); err == nil {
			t.Fatal("expected failure")
		}
		if _, ok := c.Path(l); ok {
			t.Fatal("published broken clip")
		}
		if files, err := os.ReadDir(c.Dir); err != nil || len(files) != 0 {
			t.Fatal(files, err)
		}
	}
}

func TestDuration(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sample.wav")
	for _, frames := range []int{2399, 2400, 160000, 160001} {
		if err := os.WriteFile(p, wav(frames), 0600); err != nil {
			t.Fatal(err)
		}
		if (checkWAV(p) == nil) != (frames >= 2400 && frames <= 160000) {
			t.Fatal(frames)
		}
	}
	if got := clean("  -- -Hi\x00\n there"); got != "Hi there" {
		t.Fatal(got)
	}
}

func TestPartyVariants(t *testing.T) {
	lots := []Lot{{1, "Rocket", false, "Zoom!"}, {2, "Rocket", false, "Zoom!"}, {3, "Rocket", false, "Zoom!"}}
	groups := map[string]map[string]bool{}
	for _, line := range AllLines(lots, nil) {
		group, _, _ := strings.Cut(line.Key, "/")
		if groups[group] == nil {
			groups[group] = map[string]bool{}
		}
		groups[group][line.Text] = true
	}
	for _, group := range strings.Fields("steal_intro steal_done unsold gift pot_growing making_change trade welcome finale intro sold going_once going_twice") {
		want := 3
		if strings.HasPrefix(group, "going_") {
			want = 4
		}
		if len(groups[group]) != want {
			t.Errorf("%s: %v", group, groups[group])
		}
	}
}

func TestSpokenLotNumbers(t *testing.T) {
	names := strings.Fields("one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty twenty-one twenty-two twenty-three twenty-four twenty-five twenty-six twenty-seven twenty-eight twenty-nine")
	var lots []Lot
	for i := range names {
		lots = append(lots, Lot{Number: i + 1, Name: fmt.Sprintf("Item %d", i+1), Clue: "0 to 500, then 501."})
	}
	before := append([]Lot(nil), lots...)
	intros := map[string]string{}
	for _, line := range AllLines(lots, nil) {
		intros[line.Key] = line.Text
	}
	for i, name := range names {
		got := intros[fmt.Sprintf("intro/%d", i+1)]
		if !strings.HasSuffix(got, "Item "+name+"! zero to five hundred, then 501.") || lots[i] != before[i] {
			t.Errorf("lot %d: %q, display %+v", i+1, got, lots[i])
		}
	}
	if got := spokenNumbers("Item 11B, 1.5, 1,000 and 105!"); got != "Item 11B, 1.5, 1,000 and one hundred five!" {
		t.Error(got)
	}
}

func TestSpeechServer(t *testing.T) {
	status := http.StatusOK
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Input, Voice string }
		if json.NewDecoder(r.Body).Decode(&body) != nil || r.URL.Path != "/v1/audio/speech" || body.Input != "Sold!" || body.Voice != "male" {
			t.Error(r.URL.Path, body)
		}
		w.WriteHeader(status)
		io.WriteString(w, "clip")
	}))
	defer s.Close()
	out := filepath.Join(t.TempDir(), "a.wav")
	if err := (SpeechServer{URL: s.URL}).Generate("Sold!", out); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); string(b) != "clip" {
		t.Fatalf("%q", b)
	}
	status = http.StatusServiceUnavailable
	if err := (SpeechServer{URL: s.URL}).Generate("Sold!", out); err == nil {
		t.Fatal("accepted a refusal")
	}
}

func TestSpoken(t *testing.T) {
	for text, want := range map[string]string{
		"Ivy has $45!": "Ivy has forty-five dollars!", "$20 dollars": "twenty dollars", "Item 7 is next": "Item seven is next", "Hooray": "Hooray",
	} {
		if got := Spoken(text); got != want {
			t.Errorf("%q: %q", text, got)
		}
	}
}
