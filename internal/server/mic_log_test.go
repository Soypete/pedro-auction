package server

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Soypete/pedro-auction/internal/auction"
)

func TestMicDiagnostics(t *testing.T) {
	t.Chdir(t.TempDir())
	var calls atomic.Int32
	stt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			io.WriteString(w, `{"text":"Norah!"}`)
		case 2:
			io.WriteString(w, `{"text":"private conversation"}`)
		case 3:
			http.Error(w, "private error", 500)
		case 4:
			io.WriteString(w, `{"text":"Tesa and Ofelia!"}`)
		}
	}))
	defer stt.Close()
	a := testAuction(t)
	if err := a.EnableMic(stt.URL, ""); err != nil {
		t.Fatal(err)
	}
	h := Handler(a, fstest.MapFS{}, Access{})
	micPost(h, "127.0.0.1", "?state=claim", nil)
	if err := a.Do(auction.Command{Action: "start"}); err != nil {
		t.Fatal(err)
	}
	const path = "data/mic.log"
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("logged switch", err)
	}
	wav := micWAV(32000)
	copy(wav[44:], "private audio")
	results := []string{"nora", "no-name", "error=transcription", "tessa,ophelia"}
	for i, result := range results {
		r := localRequest("POST", "/api/mic?clip="+micTicket(h), bytes.NewReader(wav))
		r.Header.Set("X-Mic-Page", "tv")
		r.Header.Set("Content-Type", "audio/wav")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		code, header := 204, result
		if i == 2 {
			code, header = 503, ""
		}
		if w.Code != code || w.Header().Get("X-Mic-Result") != header {
			t.Fatal(w.Code, w.Header())
		}
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal(info, err)
		}
		if i == 0 {
			if err := os.Chmod(path, 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != len(results) {
		t.Fatal("expected one line per clip")
	}
	for i, line := range lines {
		fields := strings.Fields(line)
		want := results[i] + []string{" drop=stale", "", "", " drop=tied"}[i]
		if len(fields) < 4 || strings.Join(fields[3:], " ") != want || fields[1] != "clip_ms=1000" || fields[3] != results[i] {
			t.Fatal("unexpected diagnostic fields", i)
		}
		if _, err := time.Parse(time.RFC3339Nano, fields[0]); err != nil {
			t.Fatal(err)
		}
		ms, err := strconv.Atoi(strings.TrimPrefix(fields[2], "transcription_ms="))
		if err != nil || ms < 0 {
			t.Fatal("invalid transcription time")
		}
	}
}
