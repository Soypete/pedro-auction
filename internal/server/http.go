package server

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/Soypete/pedro-auction/internal/auction"
)

const (
	keepAlive    = 5 * time.Second  // how often a stream proves it is alive
	writeTimeout = 10 * time.Second // a page that takes longer than this is gone
	maxAction    = 4 << 10          // bytes in a host action
)

// Codes for refusals that do not come from the auction rules.
const (
	codeBadRequest  = "bad_request"
	codeCrossOrigin = "cross_origin"
	codeNotSaved    = "not_saved"
)

const onlyHostPage = "Actions are only accepted from the host page"

// Handler serves the pages in static (host.html, room.html and what they load)
// and the API for a. Other computers need the key for every host route; the room
// routes and the static files are open to everyone on the network.
func Handler(a *Auction, static fs.FS, access Access) http.Handler {
	// Identify the actual embedded TV assets, including uncommitted local builds.
	digest := sha256.New()
	fs.WalkDir(static, ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := fs.ReadFile(static, path)
			fmt.Fprintf(digest, "%s:%d:", path, len(b))
			digest.Write(b)
		}
		return err
	})
	a.mu.Lock()
	a.buildID = fmt.Sprintf("%x", digest.Sum(nil)[:12])
	a.mu.Unlock()
	sameOrigin := http.NewCrossOriginProtection()
	sameOrigin.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		refuse(w, http.StatusForbidden, codeCrossOrigin, onlyHostPage)
	}))

	// Every host route belongs in here, behind the key.
	host := http.NewServeMux()
	host.HandleFunc("GET /host", page(static, "host.html"))
	host.HandleFunc("GET /api/host/events", asTool(a, "read_state", stream(a.subscribeHost)))
	host.Handle("POST /api/host/action", hostAction(a))
	host.Handle("POST /api/host/ask", askPedro(a))
	host.HandleFunc("GET /api/host/report/{name}", asTool(a, toolReport, report(a)))
	guarded := sameOrigin.Handler(access.hostOnly(host))

	mux := http.NewServeMux()
	mux.Handle("/api/mic", sameOrigin.Handler(access.laptopOnly(a.micRequest)))
	mux.Handle("POST /api/room/speaking", sameOrigin.Handler(access.laptopOnly(a.speakingRequest)))
	mux.Handle("/host", guarded)
	mux.Handle("/api/host/", guarded)
	mux.HandleFunc("GET /audio/{name}", a.audio)
	mux.Handle("GET /{$}", http.RedirectHandler("/host", http.StatusFound))
	mux.HandleFunc("GET /room", page(static, "room.html"))
	mux.HandleFunc("GET /api/room/events", stream(a.subscribeRoom))
	mux.Handle("GET /static/", http.StripPrefix("/static/", noCache(http.FileServerFS(static))))
	return access.knownHost(mux)
}

func page(static fs.FS, name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, static, name)
	}
}

// noCache makes a page reload pick up the files of a rebuilt binary.
func noCache(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		h.ServeHTTP(w, r)
	})
}

// stream sends each state as one server-sent event until the page goes away.
func stream(subscribe func() *subscriber) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		sub := subscribe()
		defer sub.close()
		out := http.NewResponseController(w)
		quiet := time.NewTicker(keepAlive)
		defer quiet.Stop()
		for {
			var msg []byte
			select {
			case <-r.Context().Done():
				return
			case msg = <-sub.messages:
			case <-quiet.C:
				msg = []byte("event: ping\ndata:1\n\n") // pages listen for it to notice a dead link
			}
			if out.SetWriteDeadline(time.Now().Add(writeTimeout)) != nil {
				return
			}
			if _, err := w.Write(msg); err != nil {
				return
			}
			if out.Flush() != nil {
				return
			}
		}
	}
}

type actionRequest struct {
	Action   string `json:"action"`
	Player   string `json:"player"`
	From     string `json:"from"`
	Amount   int    `json:"amount"`
	Override bool   `json:"override"`
	Lot      int    `json:"lot"`
}

type actionReply struct {
	OK      bool   `json:"ok"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

func hostAction(a *Auction) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req actionRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAction)).Decode(&req); err != nil {
			refuse(w, http.StatusBadRequest, codeBadRequest, "Could not read the action: "+err.Error())
			return
		}
		answerAction(w, req.Action, perform(a, r, auction.Command(req)))
	}
}

// perform sends an action the right way: Pi's carry its token, and the tap on a
// card runs the stored action, whatever the body says. A browser names the page it
// comes from in every POST; anything else, such as a Pi without its token, may not act.
func perform(a *Auction, r *http.Request, c auction.Command) error {
	if token := r.Header.Get(TokenHeader); token != "" {
		return a.PedroDo(r.Context(), token, c)
	}
	if r.Header.Get("Origin") == "" && r.Header.Get("Sec-Fetch-Site") == "" {
		return &auction.APIError{Code: codeCrossOrigin, Message: onlyHostPage}
	}
	if card := r.URL.Query().Get("card"); card != "" {
		id, err := strconv.Atoi(card)
		if err != nil {
			return notNow("That question is gone. Nothing was done")
		}
		return a.AnswerCard(id, r.URL.Query().Get("answer") == "yes")
	}
	return a.Do(c)
}

func answerAction(w http.ResponseWriter, action string, err error) {
	var rule *auction.APIError
	switch {
	case err == nil:
		reply(w, http.StatusOK, actionReply{OK: true})
	case errors.As(err, &rule):
		refuse(w, http.StatusConflict, rule.Code, rule.Message)
	default:
		log.Printf("action %q: %v", action, err)
		refuse(w, http.StatusInternalServerError, codeNotSaved, "Not saved to disk, so nothing changed. Try again.")
	}
}

func refuse(w http.ResponseWriter, status int, code, message string) {
	reply(w, status, actionReply{Code: code, Message: message})
}

func reply(w http.ResponseWriter, status int, body actionReply) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(mustJSON(body))
}
