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
	// These are the answers of a real kei-proxy 0.22.2, with made-up ids.
	const (
		schema = `"schema":"kei.authorize-response/v1"`
		bundle = `"policy_bundle_version":2,"policy_bundle_digest":"sha256:0000000000000000000000000000000000000000000000000000000000000000","policy_revision":1,"bundle_state":"active"`
		policy = `"policy_id":"00000000-0000-4000-8000-000000000001",` + bundle
		permit = schema + `,"decision":"permit",` + policy
		deny   = schema + `,"decision":"deny","reason_code":"policy_deny","deny_source":"policy","reason":"policy denied",` + policy
		noRule = schema + `,"decision":"deny","reason_code":"no_matching_policy","hint":"Add a policy for this target","deny_source":"policy","reason":"no policy check matched the operation",` + bundle
	)
	for _, c := range []struct {
		name    string
		status  int
		body    string
		allowed bool
		denied  string
	}{
		{"permit", 200, `{` + permit + `}` + "\n", true, ""},
		{"allow, the client's other word", 200, `{` + schema + `,"decision":"allow",` + policy + `}`, true, ""},
		{"deny", 200, `{` + deny + `}`, false, "policy_deny"},
		{"no policy", 200, `{` + noRule + `}`, false, "no_matching_policy"},
		{"another word", 200, `{` + schema + `,"decision":"permitted",` + policy + `}`, false, "no_reason"},
		{"yes in capitals", 200, `{` + schema + `,"decision":"PERMIT",` + policy + `}`, false, "no_reason"},
		{"yes as a list", 200, `{` + schema + `,"decision":["permit"],` + policy + `}`, false, "no_reason"},
		{"yes by no policy", 200, `{` + schema + `,"decision":"permit",` + bundle + `}`, false, ""},
		{"yes with a no in it", 200, `{` + permit + `,"deny_source":"policy"}`, false, ""},
		{"yes with a reason to deny", 200, `{` + permit + `,"reason_code":"policy_deny"}`, false, ""},
		{"yes with a reason", 200, `{` + permit + `,"reason":"policy denied"}`, false, ""},
		{"yes about another Tool", 200, `{` + permit + `,"Tool":"auction.sold"}`, false, ""},
		{"yes to another Action", 200, `{` + permit + `,"ACTION":"read"}`, false, ""},
		{"yes with an Error", 200, `{` + permit + `,"Error":{"code":"failed"}}`, false, ""},
		{"yes with an empty error", 200, `{` + permit + `,"error":null}`, false, ""},
		{"yes about no tool", 200, `{` + permit + `,"tool":null}`, false, ""},
		{"yes with something new", 200, `{` + permit + `,"denied":true}`, false, ""},
		{"yes as the client's own test has it", 200, `{` + schema + `,"decision":"permit","policy_id":"p-allow"}`, true, ""},
		{"asks for more", 200, `{` + schema + `,"decision":"enrollment_required"}`, false, "no_reason"},
		{"a reason that is no code", 200, `{` + schema + `,"decision":"deny","reason_code":"see http://10.0.0.1"}`, false, "no_reason"},
		{"not set up", 403, `{"error":{"code":"owner_subject_unavailable"}}`, false, ""},
		{"yes with an error status", 500, `{` + permit + `}`, false, ""},
		{"no schema", 200, `{"decision":"permit",` + policy + `}`, false, ""},
		{"yes about another tool", 200, `{` + permit + `,"tool":"auction.sold"}`, false, ""},
		{"yes about this tool", 200, `{` + permit + `,"tool":"auction.start"}`, true, ""},
		{"yes to another action", 200, `{` + permit + `,"action":"read"}`, false, ""},
		{"yes and junk", 200, `{` + permit + `} junk`, false, ""},
		{"yes twice", 200, `{` + permit + `}{` + permit + `}`, false, ""},
		{"no, then yes", 200, `{` + schema + `,"decision":"deny","decision":"permit",` + policy + `}`, false, ""},
		{"no, then yes in capitals", 200, `{` + schema + `,"decision":"deny","Decision":"permit",` + policy + `}`, false, ""},
		{"only capitals", 200, `{` + schema + `,"DECISION":"permit",` + policy + `}`, false, "no_reason"},
		{"yes with an error", 200, `{` + permit + `,"error":{"code":"broken"}}`, false, ""},
		{"yes in a list", 200, `[{` + permit + `}]`, false, ""},
		{"yes cut off", 200, `{` + permit, false, ""},
		{"yes that never ends", 200, `{` + permit + `,"reason":"` + strings.Repeat("x", 70<<10) + `"}`, false, ""},
		{"no JSON", 200, `permit`, false, ""},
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
