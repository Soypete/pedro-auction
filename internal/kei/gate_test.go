package kei

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// daemon stands in for kei-proxy serve. Unix socket paths must be short.
func daemon(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "kei")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return socket
}

func TestOnlyAClearYesAllows(t *testing.T) {
	const schema = `"schema":"kei.authorize-response/v1"`
	for _, c := range []struct {
		name    string
		status  int
		body    string
		allowed bool
		denied  string
	}{
		{"allow", 200, `{` + schema + `,"decision":"allow"}`, true, ""},
		{"deny", 200, `{` + schema + `,"decision":"deny","reason_code":"no_matching_policy"}`, false, "no_matching_policy"},
		{"asks for more", 200, `{` + schema + `,"decision":"enrollment_required"}`, false, "no_reason"},
		{"a reason that is no code", 200, `{` + schema + `,"decision":"deny","reason_code":"see http://10.0.0.1"}`, false, "no_reason"},
		{"not set up", 403, `{"error":{"code":"owner_subject_unavailable"}}`, false, ""},
		{"yes with an error status", 500, `{` + schema + `,"decision":"allow"}`, false, ""},
		{"another schema", 200, `{"decision":"allow"}`, false, ""},
		{"yes about another tool", 200, `{` + schema + `,"decision":"allow","tool":"auction.sold"}`, false, ""},
		{"yes about this tool", 200, `{` + schema + `,"decision":"allow","tool":"auction.start"}`, true, ""},
		{"yes to another action", 200, `{` + schema + `,"decision":"allow","action":"read"}`, false, ""},
		{"yes and junk", 200, `{` + schema + `,"decision":"allow"} junk`, false, ""},
		{"yes twice", 200, `{` + schema + `,"decision":"allow"}{` + schema + `,"decision":"allow"}`, false, ""},
		{"no, then yes", 200, `{` + schema + `,"decision":"deny","decision":"allow"}`, false, ""},
		{"no, then yes in capitals", 200, `{` + schema + `,"decision":"deny","Decision":"allow"}`, false, ""},
		{"only capitals", 200, `{` + schema + `,"DECISION":"allow"}`, false, "no_reason"},
		{"yes with an error", 200, `{` + schema + `,"decision":"allow","error":{"code":"broken"}}`, false, ""},
		{"yes in a list", 200, `[{` + schema + `,"decision":"allow"}]`, false, ""},
		{"yes cut off", 200, `{` + schema + `,"decision":"allow"`, false, ""},
		{"yes that never ends", 200, `{` + schema + `,"decision":"allow","reason":"` + strings.Repeat("x", 70<<10) + `"}`, false, ""},
		{"yes with a reason", 200, `{` + schema + `,"decision":"allow","reason_code":"policy_allow","policy_id":"p1","bundle_state":"current"}`, true, ""},
		{"no JSON", 200, `allow`, false, ""},
		{"empty", 200, ``, false, ""},
	} {
		var asked map[string]any
		var from *http.Request
		g := NewGate(daemon(t, func(w http.ResponseWriter, r *http.Request) {
			from = r
			json.NewDecoder(r.Body).Decode(&asked)
			w.WriteHeader(c.status)
			io.WriteString(w, c.body)
		}))
		err := g.Allow(t.Context(), "start")
		var no *Denied
		switch {
		case (err == nil) != c.allowed:
			t.Errorf("%s: %v", c.name, err)
		case c.denied != "" && (!errors.As(err, &no) || no.Reason != c.denied):
			t.Errorf("%s: %v, want a denial for %s", c.name, err, c.denied)
		case c.denied == "" && !c.allowed && !errors.Is(err, ErrUnreachable):
			t.Errorf("%s: %v, want unreachable", c.name, err)
		}
		if from.Method != "POST" || from.URL.Path != "/v1/authorize" || from.Header.Get("Authorization") != "" || asked["tool"] != "auction.start" || len(asked) != 4 {
			t.Errorf("%s: sent %s %s %v", c.name, from.Method, from.URL.Path, asked)
		}
	}
}

func TestNoDaemonIsANo(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "gone")
	if err := NewGate(socket).Allow(t.Context(), "start"); !errors.Is(err, ErrUnreachable) || strings.Contains(err.Error(), socket) {
		t.Fatal(err)
	}
	stuck := make(chan struct{})
	g := NewGate(daemon(t, func(http.ResponseWriter, *http.Request) { <-stuck }))
	t.Cleanup(func() { close(stuck) })
	began := time.Now()
	if err := g.Allow(t.Context(), "start"); !errors.Is(err, ErrUnreachable) || time.Since(began) > 2*timeout {
		t.Fatal(err, time.Since(began))
	}
}
