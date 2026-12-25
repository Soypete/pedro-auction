package server_test

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPages(t *testing.T) {
	p := newParty(t)
	for path, want := range map[string]string{"/": "HOST", "/host": "HOST", "/room": "ROOM", "/static/a.js": "JS"} {
		resp, err := http.Get(p.web.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || string(body) != want {
			t.Errorf("%s: %d %q, want %q", path, resp.StatusCode, body, want)
		}
	}
}

func TestCrossOriginActionsAreRejected(t *testing.T) {
	p := newParty(t)
	for _, tc := range []struct {
		header, value string
		want          int
	}{
		{"Origin", "https://evil.example", 403},
		{"Origin", "null", 403},
		{"Sec-Fetch-Site", "cross-site", 403},
		{"Sec-Fetch-Site", "same-site", 403},
		{"Origin", p.web.URL, 200},
	} {
		req, _ := http.NewRequest("POST", p.web.URL+"/api/host/action", strings.NewReader(`{"action":"mute"}`))
		req.Header.Set(tc.header, tc.value)
		saved := p.log.saved
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Errorf("%s: %s: got %d, want %d", tc.header, tc.value, resp.StatusCode, tc.want)
		}
		if changed := p.log.saved != saved; changed != (tc.want == 200) {
			t.Errorf("%s: %s: event saved: %t", tc.header, tc.value, changed)
		}
	}
}

func TestBadRequests(t *testing.T) {
	p := newParty(t)
	for _, body := range []string{"", "nope", `{"amount":"5"}`, `{"action":"` + strings.Repeat("x", 5000) + `"}`} {
		resp, err := http.Post(p.web.URL+"/api/host/action", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 400 {
			t.Errorf("%.20q: got %d, want 400", body, resp.StatusCode)
		}
	}
	if status, _ := p.post(action{"action": "explode"}); status != 409 {
		t.Errorf("unknown action: got %d, want 409", status)
	}
}

// An event that cannot be saved must not be applied, shown or acknowledged.
func TestFullDiskChangesNothing(t *testing.T) {
	p := newParty(t)
	p.log.full = true
	if status, code := p.post(action{"action": "start"}); status != 500 || code != "not_saved" {
		t.Fatalf("got %d %q", status, code)
	}
	p.log.full = false
	p.act("start") // the next message on both streams is this one
	p.phase("bidding")
	p.want("lot", p.state.Lot.Number, 1)
}

// Pages that stop reading must not slow the auction down.
func TestStuckPagesDoNotBlock(t *testing.T) {
	p := newParty(t)
	for range 5 {
		c, err := net.Dial("tcp", p.web.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		fmt.Fprintf(c, "GET /api/host/events HTTP/1.1\r\nHost: %s\r\n\r\n", p.web.Listener.Addr())
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 1000 { // several MB per page, more than the sockets hold
			resp, err := http.Post(p.web.URL+"/api/host/action", "application/json", bytes.NewReader([]byte(`{"action":"mute"}`)))
			if err != nil {
				t.Error(err)
				return
			}
			resp.Body.Close()
		}
	}()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		t.Fatal("a stuck page blocked the auction")
	}
}
