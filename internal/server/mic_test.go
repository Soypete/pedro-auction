package server

import (
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/Soypete/pedro-auction/internal/auction"
)

func micWAV(n int) []byte {
	b := make([]byte, 44+n)
	copy(b, "RIFF")
	copy(b[8:], "WAVEfmt ")
	copy(b[36:], "data")
	for i, v := range map[int]int{4: 36 + n, 16: 16, 20: 65537, 24: 16000, 28: 32000, 32: 16<<16 | 2, 40: n} {
		binary.LittleEndian.PutUint32(b[i:], uint32(v))
	}
	return b
}

func micPost(h http.Handler, from, query string, b []byte) int {
	if query == "" {
		query = "?clip=" + micTicket(h)
	}
	return micPage(h, from, "tv", query, b).Code
}
func micTicket(h http.Handler) string {
	return micPage(h, "127.0.0.1", "tv", "?state=start&seq=0", nil).Header().Get("X-Mic-Clip")
}
func micPage(h http.Handler, from, page, query string, b []byte) *httptest.ResponseRecorder {
	r := localRequest("POST", "/api/mic"+query, bytes.NewReader(b))
	r.Header.Set("X-Mic-Page", page)
	r.RemoteAddr = from + ":5555"
	r.Header.Set("Content-Type", "audio/wav")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestMic(t *testing.T) {
	t.Chdir(t.TempDir())
	a := testAuction(t)
	h := Handler(a, fstest.MapFS{}, Access{})
	local := func(q string, b []byte) int { return micPost(h, "127.0.0.1", q, b) }
	if local("?state=claim", nil) != 404 || !strings.Contains(string(a.hostJSON()), `"mic":"off"`) {
		t.Fatal("mic enabled by default")
	}
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, `{"text":"Tesa and Ofelia!"}`)
	}))
	defer s.Close()
	if err := a.EnableMic(s.URL, ""); err != nil {
		t.Fatal(err)
	}
	if micPost(h, "192.168.50.2", "?state=claim", nil) != 403 {
		t.Fatal("remote mic")
	}
	b := micWAV(96000)
	if local("?state=claim", nil) != 204 || local("", b) != 204 || calls.Load() != 0 {
		t.Fatal("listened outside bidding")
	}
	if err := a.Do(auction.Command{Action: auction.ActStart}); err != nil {
		t.Fatal(err)
	}
	host, room := a.subscribeHost(), a.subscribeRoom()
	defer host.close()
	defer room.close()
	if !bytes.Contains(<-host.messages, []byte(`"mic":"on"`)) || bytes.Contains(<-room.messages, []byte("mic")) {
		t.Fatal("mic visibility")
	}
	seq := a.state.Seq
	if local("", micWAV(96002)) != 400 || local("", []byte("bad")) != 400 || local("", b) != 204 || calls.Load() != 1 {
		t.Fatal("clip validation")
	}
	select {
	case msg := <-host.messages:
		if string(msg) != "event: heard\ndata: "+`{"at_ms":100,"id":1,"players":["tessa","ophelia"]}`+"\n\n" {
			t.Fatal(string(msg))
		}
	default:
		t.Fatal("no suggestion")
	}
	if a.state.Seq != seq || len(room.messages) > 0 {
		t.Fatal("suggestion escaped host")
	}
	if local("?state=off", nil) != 204 || local("", b) != 410 || calls.Load() != 1 {
		t.Fatal("off")
	}
}

func TestMicDropsBacklogAndStaleResult(t *testing.T) {
	t.Chdir(t.TempDir())
	a := testAuction(t)
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(started)
			<-release
		}
		io.WriteString(w, `{"text":"Ben"}`)
	}))
	defer s.Close()
	if err := a.EnableMic(s.URL, ""); err != nil {
		t.Fatal(err)
	}
	if err := a.Do(auction.Command{Action: auction.ActStart}); err != nil {
		t.Fatal(err)
	}
	h := Handler(a, fstest.MapFS{}, Access{})
	micPost(h, "127.0.0.1", "?state=claim", nil)
	post := func() { micPost(h, "127.0.0.1", "", micWAV(16000)) }
	done := make(chan struct{})
	go func() { defer close(done); post() }()
	<-started
	post()
	err := a.Do(auction.Command{Action: auction.ActBid, Player: "ben", Amount: 20})
	close(release)
	<-done
	a.Do(auction.Command{Action: auction.ActPause})
	post()
	b, readErr := os.ReadFile("data/mic.log")
	if readErr != nil {
		t.Fatal(readErr)
	}
	for _, reason := range []string{"drop=busy", "drop=stale", "drop=not-live"} {
		if !strings.Contains(string(b), reason) || strings.Contains(string(b), "Ben") {
			t.Fatal("missing reason or leaked transcript", reason)
		}
	}
	if err != nil || calls.Load() != 1 || a.mic.id != 1 || a.state.HighBid != 20 {
		t.Fatal(err, calls.Load(), a.mic.id)
	}
}

func TestMicFailureAndExpiry(t *testing.T) {
	t.Chdir(t.TempDir())
	a := testAuction(t)
	if a.EnableMic("http://example.com:1234", "") == nil {
		t.Fatal("accepted remote transcription")
	}
	var success atomic.Bool
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if success.Load() {
			io.WriteString(w, `{"text":"Ben"}`)
			return
		}
		w.WriteHeader(500)
	}))
	defer s.Close()
	if err := a.EnableMic(s.URL, ""); err != nil {
		t.Fatal(err)
	}
	h := Handler(a, fstest.MapFS{}, Access{})
	now := int64(100)
	a.now = func() int64 { return now }
	micPost(h, "127.0.0.1", "?state=claim", nil)
	now += 16000
	if err := a.Tick(); err != nil || a.mic.status != "off" {
		t.Fatal("stale mic", err)
	}
	if err := a.Do(auction.Command{Action: auction.ActStart}); err != nil {
		t.Fatal(err)
	}
	micPost(h, "127.0.0.1", "?state=claim", nil)
	post := func(want int, status string) {
		t.Helper()
		if code := micPost(h, "127.0.0.1", "", micWAV(16000)); code != want || a.mic.status != status {
			t.Fatal(code, a.mic.status)
		}
	}
	post(503, "on")
	post(503, "on")
	success.Store(true)
	post(204, "on")
	success.Store(false)
	for _, manual := range []bool{false, true} {
		post(503, "on")
		micPost(h, "127.0.0.1", "?state=on", nil)
		post(503, "on")
		post(503, "unavailable")
		now += 4999
		micPost(h, "127.0.0.1", "?state=on", nil)
		post(204, "unavailable")
		if a.mic.id > 1 {
			t.Fatal("duplicate suggestion")
		}
		if manual {
			micPost(h, "127.0.0.1", "?state=off", nil)
		}
		now++
		if err := a.Tick(); err != nil {
			t.Fatal(err)
		}
		if manual {
			if a.mic.status != "off" {
				t.Fatal("manual stop ignored")
			}
		} else if a.mic.status != "on" {
			t.Fatal("did not recover")
		}
	}
}
