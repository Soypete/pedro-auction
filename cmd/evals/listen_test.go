package main

import (
	"bytes"
	"encoding/json"
	"github.com/Soypete/pedro-auction/internal/auctiontest"
	"github.com/Soypete/pedro-auction/internal/voice"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
)

type silence struct{}

func (silence) Generate(_, path string) error {
	return os.WriteFile(path, mix(make([]float64, 4800), nil, 0, 0), 0600)
}

func TestListen(t *testing.T) {
	t.Chdir(t.TempDir())
	cache := voice.Cache{Generator: silence{}}
	lines := selectLines(voice.AllLines(nil, namesOf(auctiontest.Players(t))), "listen", true, 1)
	_, missing := loadClips(cache, lines)
	if len(missing) != 57+29+61+10 {
		t.Fatal(len(missing))
	}
	for _, line := range lines {
		if _, err := cache.Ensure(line); err != nil {
			t.Fatal(err)
		}
	}
	clips, missing := loadClips(cache, lines)
	if len(missing) > 0 || len(clips) != 157 {
		t.Fatal(missing, len(clips))
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		idx := int(calls.Add(1)-1) % (3 * len(clips))
		f, _, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		defer f.Close()
		b, err := io.ReadAll(f)
		if err != nil || len(b) != 9644 || bytes.Equal(b[44:], make([]byte, 9600)) != (idx%3 == 0) {
			t.Error("unexpected mix")
		}
		text := "Sold!"
		if clips[idx/3].want != 0 {
			text = ""
		}
		if idx == 0 {
			text = "$35"
		}
		json.NewEncoder(w).Encode(map[string]string{"text": text})
	}))
	defer server.Close()
	if err := run([]string{"listen", "-full", "-players", auctiontest.File(), "-url", server.URL, "-max-wrong", "0"}); err == nil {
		t.Fatal("wrong suggestion passed")
	}
	data, err := os.ReadFile("data/evals/listen.json")
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Result listenReport
		OK     bool
	}
	if err = json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	r := report.Result
	if report.OK || r.Wrong != 1 || r.Missing != 171 || r.Correct != 299 || r.MedianMS <= 0 || r.SlowestMS < r.MedianMS || len(r.Levels) != 3 {
		t.Fatal(report)
	}
}

func TestMixRepeatable(t *testing.T) {
	a, b := []float64{1, -1, 0, 0}, []float64{.5, -.5}
	x := mix(a, b, 7, .4)
	if !bytes.Equal(x, mix(a, b, 7, .4)) || bytes.Equal(x, mix(a, b, 8, .4)) {
		t.Fatal("seed mismatch")
	}
	if le.Uint16(x[44:]) != 32767 || le.Uint16(x[46:]) != 32768 {
		t.Fatal("sample overflow")
	}
}

func TestNamesEval(t *testing.T) {
	t.Chdir(t.TempDir())
	lines := voice.AllLines(nil, namesOf(auctiontest.Players(t)))
	if len(selectLines(lines, "listen", false, 1)) != 20 {
		t.Fatal("listen sample size")
	}
	cache := voice.Cache{Generator: silence{}}
	for _, line := range selectLines(lines, "names", false, 1) {
		if _, err := cache.Ensure(line); err != nil {
			t.Fatal(err)
		}
	}
	names := namesOf(auctiontest.Players(t))
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := int(calls.Add(1) - 1)
		text := "Sold to Nora!"
		if i < 58 {
			text = names[i/2]
		}
		if i == 59 {
			text = "twenty dollars!"
		}
		json.NewEncoder(w).Encode(map[string]string{"text": text})
	}))
	defer s.Close()
	if err := run([]string{"names", "-players", auctiontest.File(), "-url", s.URL}); err != nil || calls.Load() != 60 {
		t.Fatal(err, calls.Load())
	}
}
