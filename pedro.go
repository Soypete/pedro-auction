package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Soypete/pedro-auction/internal/kei"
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
// event log: time, tool, known arguments, result and duration, never what was said. The
// decisions about them, and about Pedro's own lines, go to a second log.
func startPedro(ctx context.Context, a *server.Auction, o options, port int) (io.Closer, error) {
	log, err := openLog(o.log, "pi.log")
	if err != nil {
		return nil, err
	}
	decisions, err := openLog(o.log, "decisions.jsonl")
	if err != nil {
		log.Close()
		return nil, err
	}
	pi := pilot.New(ctx, pilot.Config{
		Command:  []string{piScript, "--mode", "rpc"},
		Env:      []string{fmt.Sprintf("AUCTION_URL=http://127.0.0.1:%d", port), "MODEL_URL=" + o.model.URL, "MODEL_NAME=" + o.model.Name},
		TokenEnv: "PEDRO_TOKEN",
		Timeout:  piTimeout,
		Restart:  piRestart,
		Called:   func(c pilot.Call) { json.NewEncoder(log).Encode(logged(a, c)) },
	})
	csv := report.Paths(o.log)
	setup := server.PedroSetup{
		Reports:  map[string]string{"items": csv[0], "people": csv[1], "history": csv[2]},
		Thinking: o.thinking,
		Show:     o.show,
		Decided:  func(d server.Decision) { json.NewEncoder(decisions).Encode(d) },
	}
	if socket := os.Getenv("KEI_RUNTIME_SOCKET_PATH"); socket != "" {
		setup.Gate = kei.NewGate(socket)
		fmt.Println("Every tool call of Pi's is checked with Kei first")
	}
	a.EnablePedro(ctx, pi, setup)
	return closers{log, decisions}, nil
}

// openLog opens a log beside the event log that only this user can read.
func openLog(eventLog, name string) (*os.File, error) {
	return os.OpenFile(filepath.Join(filepath.Dir(eventLog), name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}

type closers []io.Closer

func (c closers) Close() error {
	var errs []error
	for _, one := range c {
		errs = append(errs, one.Close())
	}
	return errors.Join(errs...)
}

type loggedCall struct {
	Time   string         `json:"time"`
	Tool   string         `json:"tool"`
	Args   map[string]any `json:"args,omitempty"`
	Result string         `json:"result"`
	MS     int64          `json:"ms"`
}

// logged leaves out the text of a result: it can repeat what Pi was told.
func logged(a *server.Auction, c pilot.Call) loggedCall {
	result := "failed"
	switch {
	case strings.HasPrefix(c.Result, "Not done yet"):
		result = "needs tap"
	case strings.HasPrefix(c.Result, "Refused"):
		result = "refused"
	case !c.Failed:
		result = "ok"
	}
	tool, args := a.KnownCall(c.Tool, c.Args)
	return loggedCall{c.At.Format("2006-01-02T15:04:05.000Z07:00"), tool, args, result, c.Took.Milliseconds()}
}
