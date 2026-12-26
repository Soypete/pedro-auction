package server

import (
	"encoding/json"
	"net/http"
)

// TokenHeader marks a request as Pi's. Its value is the running process's token.
const TokenHeader = "X-Pedro-Token"

// ToolHeader names the reading tool that a request of Pi's belongs to.
const ToolHeader = "X-Pedro-Tool"

const toolReport = "read_report"

// asTool asks Kei before one of Pi's reading tools gets its answer. The phone's
// own requests carry no such header, and neither does the state Pi gets with
// every request; a report is always a tool's, so there Pi's token is enough.
func asTool(a *Auction, tool string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get(TokenHeader)
		if r.Header.Get(ToolHeader) != "" || token != "" && tool == toolReport {
			if err := a.PedroMayUse(r.Context(), token, tool); err != nil {
				answerAction(w, tool, err)
				return
			}
		}
		next(w, r)
	}
}

// askPedro takes the phone's requests: open or cancel the listening window, a typed
// question, the wake word switch, or who runs the auction.
func askPedro(a *Auction) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Listen *bool  `json:"listen"`
			Wake   *bool  `json:"wake_word"`
			Show   *bool  `json:"show"`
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
		case req.Show != nil:
			err = a.SetShow(*req.Show)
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
