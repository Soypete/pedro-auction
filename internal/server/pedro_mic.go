package server

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"time"
)

// maxPedroClip is a phrase of up to eight seconds, after a tap on Ask Pedro.
const maxPedroClip = 44 + 8*16000*2

// micForPedro takes the phrase the TV page recorded while the window was open. It
// never bids and never starts an item: without a window the clip is dropped
// before it is even transcribed.
func (a *Auction) micForPedro(w http.ResponseWriter, r *http.Request, page string) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	a.mu.Lock()
	arrived, m := a.now(), &a.mic
	if m.owner != page { // another TV tab has the mic
		a.mu.Unlock()
		w.WriteHeader(http.StatusConflict)
		return
	}
	if a.pedro.window == nil || a.mic.busy || a.mic.status != "on" {
		a.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	m.busy, m.cancel = true, cancel
	gen := m.generation
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		if m.generation == gen {
			m.busy, m.cancel = false, nil
		}
		a.mu.Unlock()
	}()
	diagnostic := micDiagnostic{at: time.Now(), result: "error=invalid-wav"}
	defer func() { diagnostic.record() }()
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPedroClip))
	if err != nil || r.Header.Get("Content-Type") != "audio/wav" || !validWAV(b) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	diagnostic.clipMS = (len(b) - 44) / 32
	start := time.Now()
	text, err := a.mic.client.Transcribe(ctx, b)
	diagnostic.elapsed = time.Since(start)
	if err != nil {
		diagnostic.result = "error=pedro"
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	diagnostic.result = "pedro"
	if !a.micCurrent(gen) {
		diagnostic.result = "drop=stale"
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// The page says how long ago the phrase began. The clip alone is shorter: the
	// silence at its end is cut off.
	ago, _ := strconv.ParseInt(r.URL.Query().Get("ago"), 10, 64)
	began := arrived - min(max(ago, int64(diagnostic.clipMS)), marksKeptMS)
	a.mu.Lock()
	asked := a.asOfTime(began)
	a.mu.Unlock()
	a.SlowLane(text, asked, began, int64(diagnostic.clipMS))
	w.WriteHeader(http.StatusNoContent)
}

// micCurrent says whether the mic is still the one a clip came from: on, and not
// taken over by another TV tab.
func (a *Auction) micCurrent(generation int) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.mic.generation == generation
}
