package server

import (
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/listen"
)

// All fields are protected by Auction.mu. A transcription never holds it.
type microphone struct {
	owner                          string
	cancel                         context.CancelFunc
	readyAt                        int64
	clip                           *capture
	serial, revision, changed, ask int
	asks                           int // how often the host changed the asked price
	recent                         map[string]int64
	client                         *listen.Client
	status                         string
	last                           int64
	generation, id                 int
	busy                           bool
	failures                       int
	retryAt                        int64
}

// EnableMic lets the TV page send what it hears to the speech server at url,
// on this computer. A container sets containerHost, its name for that computer.
func (a *Auction) EnableMic(url, containerHost string) error {
	if url == "" {
		return nil
	}
	c, err := listen.NewClient(url, "lfm3-audio-2b", containerHost)
	if err != nil {
		return err
	}
	a.mic.client = c
	return nil
}

// Invalidate an in-flight transcription before letting the next tab start.
// The old request's deferred cleanup must not clear the new tab's busy flag.
func (m *microphone) release() {
	if m.cancel != nil {
		m.cancel()
	}
	m.cancel = nil
	m.owner = ""
	m.busy = false
	m.clip = nil
	m.generation++
	m.retryAt = 0
	m.failures = 0
}

func (a *Auction) setMic(status string) {
	if a.mic.status == status {
		return
	}
	a.mic.failures = 0
	a.mic.status = status
	a.mic.generation++
	a.mic.clip = nil
	a.host.send(a.hostJSON(), 0)
}

// A heartbeat must neither reset consecutive failures nor end a cooldown early.
func (a *Auction) tickMic(now int64) {
	if now-a.mic.last > 15000 && (a.mic.status == "on" || a.mic.retryAt != 0) {
		a.mic.release()
		a.setMic("off")
	} else if a.mic.retryAt != 0 && now >= a.mic.retryAt {
		a.mic.retryAt = 0
		a.setMic("on")
	}
}

func (a *Auction) bidPhase() bool {
	switch a.state.Phase {
	case auction.PhaseBidding, auction.PhaseGoingOnce, auction.PhaseGoingTwice:
		return !a.state.Paused
	}
	return false
}

func (a *Auction) listening() bool {
	return (a.bidPhase() || a.readyForVoice()) && a.mic.status == "on"
}

const maxClip = 44 + 3*16000*2

// Accept only the browser's canonical mono 16 kHz signed PCM layout.
func validClip(b []byte) bool { return len(b) <= maxClip && validWAV(b) }

func validWAV(b []byte) bool {
	le := binary.LittleEndian
	return len(b) > 44 && len(b)%2 == 0 && string(b[:4]) == "RIFF" &&
		int(le.Uint32(b[4:])) == len(b)-8 && string(b[8:16]) == "WAVEfmt " &&
		le.Uint32(b[16:]) == 16 && le.Uint16(b[20:]) == 1 && le.Uint16(b[22:]) == 1 &&
		le.Uint32(b[24:]) == 16000 && le.Uint32(b[28:]) == 32000 && le.Uint16(b[32:]) == 2 &&
		le.Uint16(b[34:]) == 16 && string(b[36:40]) == "data" && int(le.Uint32(b[40:])) == len(b)-44
}

func (a *Auction) micRequest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if a.mic.client == nil {
		w.WriteHeader(404)
		return
	}
	page := r.Header.Get("X-Mic-Page")
	if page == "" || len(page) > 64 {
		// The page stops its microphone at once on Retry-After.
		w.Header().Set("Retry-After", "5")
		http.Error(w, "Reload the TV page", http.StatusGone)
		return
	}
	if r.Method == "GET" {
		w.WriteHeader(204)
		return
	}
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	if r.URL.Query().Has("pedro") {
		a.micForPedro(w, r, page)
		return
	}
	a.mu.Lock()
	status := r.URL.Query().Get("state")
	m := &a.mic
	if status == "claim" {
		m.release()
		m.owner = page
		status = "on"
	} else if m.owner != page {
		code := http.StatusConflict
		if m.owner == "" {
			code = http.StatusGone
		}
		a.mu.Unlock()
		w.WriteHeader(code)
		return
	}
	switch status {
	case "quiet":
		seq, _ := strconv.Atoi(r.URL.Query().Get("seq"))
		a.quiet(seq)
		a.mu.Unlock()
		w.WriteHeader(204)
		return
	case "start":
		a.cancelPrompt()
		seq, _ := strconv.Atoi(r.URL.Query().Get("seq"))
		if c := a.beginCapture(seq); c != nil {
			w.Header().Set("X-Mic-Clip", c.id)
		}
		a.mu.Unlock()
		w.WriteHeader(204)
		return
	case "cancel":
		if c := a.mic.clip; c != nil && c.id == r.URL.Query().Get("clip") {
			a.mic.clip = nil
		}
		a.mu.Unlock()
		w.WriteHeader(204)
		return
	case "on", "off", "unavailable":
		if status != "on" {
			m.release()
		}
		a.mic.last = a.now()
		if status != "on" || a.mic.last >= a.mic.retryAt {
			a.mic.retryAt = 0
			a.setMic(status)
		}
		a.mu.Unlock()
		w.WriteHeader(204)
		return
	case "":
	default:
		a.mu.Unlock()
		w.WriteHeader(400)
		return
	}
	if !a.listening() || a.mic.busy {
		result := "drop=not-live"
		if a.mic.busy {
			result = "drop=busy"
		}
		a.mu.Unlock()
		d := micDiagnostic{at: time.Now(), result: result}
		if r.ContentLength > 44 && r.ContentLength <= maxClip {
			d.clipMS = int(r.ContentLength-44) / 32
		}
		d.record()
		w.WriteHeader(204)
		return
	}
	c := a.mic.clip
	if c == nil || c.id != r.URL.Query().Get("clip") || a.now()-c.at > 3500 {
		a.mu.Unlock()
		w.WriteHeader(204)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	m.cancel = cancel
	a.mic.busy = true
	gen := a.mic.generation
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		if a.mic.clip == c {
			a.mic.clip = nil
		}
		if m.generation == gen {
			m.busy = false
			m.cancel = nil
		}
		a.mu.Unlock()
	}()
	// Registered before the final unlock defer, so disk I/O never holds
	// the auction mutex. The busy flag serializes clips, not host bids.
	diagnostic := micDiagnostic{at: time.Now(), result: "error=invalid-wav"}
	defer diagnostic.record()
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxClip))
	if err != nil || r.Header.Get("Content-Type") != "audio/wav" || !validClip(b) {
		w.WriteHeader(400)
		return
	}
	diagnostic.clipMS = (len(b) - 44) / 32 // 16 mono samples per millisecond, two bytes each
	start := time.Now()
	text, err := a.mic.client.Transcribe(ctx, b)
	diagnostic.elapsed = time.Since(start)
	if err == nil && a.micCurrent(gen) && a.SlowLane(text, c.asked, c.at, int64(diagnostic.clipMS)) {
		diagnostic.result = "pedro"
		a.mu.Lock()
		a.mic.failures = 0
		a.mu.Unlock()
		w.WriteHeader(204)
		return
	}
	if listen.Pedro(text) {
		text = ""
	}
	ids := a.roster.Names(text)
	diagnostic.result = micResult(ids, err)
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.Context().Err() != nil || gen != a.mic.generation || !a.listening() || a.mic.clip != c {
		diagnostic.result += " drop=stale"
		w.WriteHeader(204)
		return
	}
	if err != nil {
		a.mic.failures++
		if a.mic.failures >= 3 {
			a.mic.retryAt = a.now() + 5000
			m.busy = false
			m.cancel = nil
			a.setMic("unavailable")
			w.Header().Set("Retry-After", "5")
		}
		w.WriteHeader(503)
		return
	}
	a.mic.failures = 0
	if c.ready {
		if len(ids) > 0 {
			diagnostic.result += " drop=not-live"
		}
		if err := a.spokenStart(c, text, w); err != nil {
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(204)
		return
	}
	if !a.bidPhase() {
		diagnostic.result += " drop=stale"
		w.WriteHeader(204)
		return
	}
	w.Header().Set("X-Mic-Result", diagnostic.result)
	reason, err := a.heard(c, ids, w)
	if reason != "" {
		diagnostic.result += " drop=" + reason
	}
	if err != nil {
		w.WriteHeader(500)
		return
	}
	w.WriteHeader(204)
}

// Suggestions are ephemeral and must never displace an auction state.
func (b *broadcaster) heard(data []byte) {
	msg := frame("event: heard\n", data)
	b.mu.Lock()
	defer b.mu.Unlock()
	for s := range b.subs {
		if len(s.messages) < backlog-1 {
			s.messages <- msg
		}
	}
}
