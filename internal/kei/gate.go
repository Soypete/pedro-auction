// Package kei asks a local kei-proxy whether Pi may use a tool. It talks to
// `kei-proxy serve` over that program's owner-only Unix socket. The daemon holds
// the credential; this side needs none and sends none.
package kei

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"time"
)

const (
	// ToolPrefix comes before a tool's name in Kei, so that "auction.start" cannot
	// be mistaken for another program's "start".
	ToolPrefix = "auction."

	timeout = time.Second // Pi's three seconds must be enough for this too
)

// ErrUnreachable means that Kei gave no usable answer. It is a refusal.
var ErrUnreachable = errors.New("kei-proxy gave no answer")

// Denied is Kei's no.
type Denied struct{ Reason string }

func (d *Denied) Error() string { return "kei denied it: " + d.Reason }

// Gate decides tool calls through the daemon at one socket.
type Gate struct{ client *http.Client }

func NewGate(socket string) *Gate {
	var d net.Dialer
	return &Gate{&http.Client{Timeout: timeout, Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return d.DialContext(ctx, "unix", socket)
		},
	}}}
}

// reasonCode keeps anything but a plain code, such as an address, out of the log.
var reasonCode = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// Allow returns nil only when Kei clearly allows the tool. It sends the tool's
// name and no arguments: players' names stay in the auction.
func (g *Gate) Allow(ctx context.Context, tool string) error {
	body, err := json.Marshal(map[string]string{"schema": "kei.authorize-request/v1", "tool": ToolPrefix + tool, "action": "execute", "framework": "pi"})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://kei-proxy/v1/authorize", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := g.client.Do(req)
	if err != nil {
		return ErrUnreachable // the error itself names the socket
	}
	defer res.Body.Close()
	var answer struct {
		Schema   string
		Decision string
		Code     string `json:"reason_code"`
		Error    struct{ Code string }
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&answer)
	code := answer.Code + answer.Error.Code
	if !reasonCode.MatchString(code) {
		code = "no_reason"
	}
	switch {
	case err != nil:
		return ErrUnreachable
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("%w: HTTP %d, %s", ErrUnreachable, res.StatusCode, code)
	case answer.Schema != "kei.authorize-response/v1":
		return ErrUnreachable
	case answer.Decision != "allow":
		return &Denied{code}
	}
	return nil
}
