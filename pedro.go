package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Soypete/pedro-auction/internal/banter"
	"github.com/Soypete/pedro-auction/internal/pilot"
	"github.com/Soypete/pedro-auction/internal/report"
	"github.com/Soypete/pedro-auction/internal/server"
)

const (
	piScript  = "scripts/pi.sh"
	piTimeout = 12 * time.Second
	piRestart = 2 * time.Second
)

// startPedro runs Pi beside the auction and logs its tool calls next to the
// event log: time, tool, arguments, result and duration, never what was said.
func startPedro(ctx context.Context, a *server.Auction, eventLog string, port int, model banter.Model) (*os.File, error) {
	log, err := os.OpenFile(filepath.Join(filepath.Dir(eventLog), "pi.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	pi := pilot.New(ctx, pilot.Config{
		Command:  []string{piScript, "--mode", "rpc"},
		Env:      []string{fmt.Sprintf("AUCTION_URL=http://127.0.0.1:%d", port), "MODEL_URL=" + model.URL, "MODEL_NAME=" + model.Name},
		TokenEnv: "PEDRO_TOKEN",
		Timeout:  piTimeout,
		Restart:  piRestart,
		Called:   func(c pilot.Call) { json.NewEncoder(log).Encode(logged(c)) },
	})
	csv := report.Paths(eventLog)
	a.EnablePedro(ctx, pi, map[string]string{"items": csv[0], "people": csv[1], "history": csv[2]})
	return log, nil
}

type loggedCall struct {
	Time   string          `json:"time"`
	Tool   string          `json:"tool"`
	Args   json.RawMessage `json:"args,omitempty"`
	Result string          `json:"result"`
	MS     int64           `json:"ms"`
}

func logged(c pilot.Call) loggedCall {
	result := []rune(c.Result)
	switch { // a success carries the whole state, which the event log has
	case strings.HasPrefix(c.Result, "Not done yet"):
		result = []rune("needs tap")
	case strings.HasPrefix(c.Result, "Refused"):
	case !c.Failed:
		result = []rune("ok")
	}
	return loggedCall{c.At.Format("2006-01-02T15:04:05.000Z07:00"), c.Tool, c.Args, string(result[:min(len(result), 200)]), c.Took.Milliseconds()}
}
