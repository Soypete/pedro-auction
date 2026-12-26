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
	"slices"
	"strings"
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

// Allow returns nil only for one complete, unambiguous yes to exactly this tool. It
// sends the tool's name and no arguments: players' names stay in the auction.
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
	answer, err := decision(res.Body)
	if err != nil {
		return ErrUnreachable
	}
	code := answer.text("reason_code")
	if !reasonCode.MatchString(code) {
		code = "no_reason"
	}
	switch {
	case res.StatusCode != http.StatusOK:
		if inner := answer.errorCode(); reasonCode.MatchString(inner) {
			code = inner
		}
		return fmt.Errorf("%w: HTTP %d, %s", ErrUnreachable, res.StatusCode, code)
	case answer.text("schema") != "kei.authorize-response/v1":
		return ErrUnreachable
	case !yes(answer.text("decision")):
		return &Denied{code}
	case !answer.only(ToolPrefix + tool), answer.text("policy_id") == "":
		return ErrUnreachable // it says yes and something else as well
	}
	return nil
}

// yes knows the two words for it: kei-proxy 0.22.2 says "permit", and Kei's own
// client also takes "allow".
func yes(decision string) bool { return decision == "permit" || decision == "allow" }

// object is one JSON object whose names were all different.
type object map[string]json.RawMessage

const largest = 64 << 10

// decision reads exactly one JSON object and nothing after it. Go's own decoder
// takes the last of two equal names, in any letter case; here two are an error.
func decision(r io.Reader) (object, error) {
	b, err := io.ReadAll(io.LimitReader(r, largest+1))
	if err != nil {
		return nil, err
	}
	if len(b) > largest || !json.Valid(b) { // Valid also refuses anything after it
		return nil, errors.New("not one JSON answer")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	if start, err := d.Token(); err != nil || start != json.Delim('{') {
		return nil, errors.New("not an object")
	}
	o, seen := object{}, map[string]bool{}
	for d.More() {
		name, err := d.Token()
		if err != nil {
			return nil, err
		}
		key := name.(string)
		if low := strings.ToLower(key); seen[low] {
			return nil, errors.New("a name came twice")
		} else {
			seen[low] = true
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return nil, err
		}
		o[key] = value
	}
	return o, nil
}

// text is the string under a name, or "" for anything else.
func (o object) text(name string) string {
	var s string
	if json.Unmarshal(o[name], &s) != nil {
		return ""
	}
	return s
}

// plainYes lists all that a yes of the pinned kei-proxy holds. A reason, an error or
// anything else, in whatever spelling, makes it something other than a plain yes.
var plainYes = []string{"schema", "decision", "policy_id", "policy_bundle_version", "policy_bundle_digest", "policy_revision", "bundle_state"}

// only is true for a plain yes. It may repeat the tool and the action it was asked
// about, but not name others.
func (o object) only(tool string) bool {
	for name := range o {
		switch {
		case slices.Contains(plainYes, name):
		case name == "tool" && o.text(name) == tool:
		case name == "action" && o.text(name) == "execute":
		default:
			return false
		}
	}
	return true
}

func (o object) errorCode() string {
	var e struct{ Code string }
	json.Unmarshal(o["error"], &e)
	return e.Code
}
