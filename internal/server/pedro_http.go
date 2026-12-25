package server

import (
	"encoding/json"
	"net/http"
)

// TokenHeader marks a request as Pi's. Its value is the running process's token.
const TokenHeader = "X-Pedro-Token"

// askPedro takes the phone's requests: open or cancel the listening window, a typed
// question, or the wake word switch.
func askPedro(a *Auction) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Listen *bool  `json:"listen"`
			Wake   *bool  `json:"wake_word"`
			Text   string `json:"text"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAction)).Decode(&req); err != nil {
			refuse(w, http.StatusBadRequest, codeBadRequest, "Could not read the question: "+err.Error())
			return
		}
		var err error
		switch {
		case req.Wake != nil:
			a.SetWakeWord(*req.Wake)
		case req.Listen == nil:
			err = a.AskPedro(req.Text)
		case *req.Listen:
			err = a.OpenPedro()
		default:
			a.ClosePedro()
		}
		answerAction(w, "ask", err)
	}
}

func report(a *Auction) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path, ok := a.PedroReport(r.Header.Get(TokenHeader), r.PathValue("name"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, path)
	}
}

// speakingRequest is for the TV page on this computer, like the mic.
func (a *Auction) speakingRequest(w http.ResponseWriter, r *http.Request) {
	a.Speaking(r.URL.Query().Get("on") == "1")
	w.WriteHeader(http.StatusNoContent)
}
