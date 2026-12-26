package server_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/auctiontest"
	"github.com/Soypete/pedro-auction/internal/eventlog"
	"github.com/Soypete/pedro-auction/internal/server"
)

const (
	laptop = "192.168.50.14:8080"
	phone  = "192.168.50.50:51000"
	kid    = "192.168.50.66:52000"
)

// network is a server on the Wi-Fi, reached by requests from made-up addresses.
type network struct {
	t       *testing.T
	handler http.Handler
	key     string
}

func newNetwork(t *testing.T) *network {
	t.Helper()
	dir := t.TempDir()
	a := newQuietAuction(t)
	key, err := server.LoadHostKey(filepath.Join(dir, "host.key"))
	if err != nil {
		t.Fatal(err)
	}
	pages := fstest.MapFS{"host.html": {Data: []byte("HOST")}, "room.html": {Data: []byte("ROOM")}, "a.js": {Data: []byte("JS")}}
	_, secret, _ := strings.Cut(key.Link(netip.MustParseAddrPort(laptop)), "key=")
	return &network{t, server.Handler(a, pages, server.Access{Key: key}), secret}
}

// ask sends one request from an address to the laptop's. Event streams are cut
// off after their first message.
func (n *network) ask(from, method, path string, change ...func(*http.Request)) *http.Response {
	n.t.Helper()
	local := laptop
	if strings.HasPrefix(from, "127.") {
		local = "127.0.0.1:8080"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ctx = context.WithValue(ctx, http.LocalAddrContextKey, net.Addr(net.TCPAddrFromAddrPort(netip.MustParseAddrPort(local))))
	r := httptest.NewRequest(method, "http://"+local+path, strings.NewReader(`{"action":"mute"}`)).WithContext(ctx)
	r.RemoteAddr = from
	for _, f := range change {
		f(r)
	}
	w := &firstMessage{httptest.NewRecorder(), cancel}
	n.handler.ServeHTTP(w, r)
	return w.Result()
}

type firstMessage struct {
	*httptest.ResponseRecorder
	stop func()
}

func (w *firstMessage) SetWriteDeadline(time.Time) error { return nil }
func (w *firstMessage) Flush()                           { w.ResponseRecorder.Flush(); w.stop() }

func cookie(value string) func(*http.Request) {
	return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "candy_host", Value: value}) }
}

func header(name, value string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set(name, value) }
}

func (n *network) want(status int, resp *http.Response) {
	n.t.Helper()
	if resp.StatusCode != status {
		n.t.Fatalf("got status %d, want %d", resp.StatusCode, status)
	}
}

var (
	own  = header("Origin", "http://"+laptop) // as the host page's own requests
	here = header("Origin", "http://127.0.0.1:8080")
)

var hostRoutes = []struct{ method, path string }{
	{"GET", "/host"}, {"GET", "/api/host/events"}, {"POST", "/api/host/action"}, {"GET", "/api/host/anything"},
}

func TestHostRoutesNeedTheKeyFromTheNetwork(t *testing.T) {
	t.Parallel()
	n := newNetwork(t)
	for _, route := range hostRoutes {
		n.want(403, n.ask(kid, route.method, route.path))
		// Headers cannot make a request local.
		n.want(403, n.ask(kid, route.method, route.path, header("X-Forwarded-For", "127.0.0.1"), header("X-Real-IP", "127.0.0.1"), header("Forwarded", "for=127.0.0.1")))
	}
	for _, route := range hostRoutes[:3] {
		n.want(200, n.ask("127.0.0.1:50000", route.method, route.path, here))
		n.want(200, n.ask(phone, route.method, route.path, cookie(n.key), own))
	}
	for _, route := range hostRoutes[:3] {
		n.want(403, n.ask(kid, route.method, route.path, cookie(n.key[:21]+"!")))
	}
}

func TestPhoneLogin(t *testing.T) {
	t.Parallel()
	n := newNetwork(t)
	resp := n.ask(phone, "GET", "/host?key="+n.key)
	n.want(303, resp)
	if to := resp.Header.Get("Location"); to != "/host" {
		t.Errorf("redirected to %q", to)
	}
	c := resp.Cookies()[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.MaxAge <= 0 {
		t.Errorf("cookie is %+v", c)
	}
	n.want(200, n.ask(phone, "GET", "/host", cookie(c.Value)))
	n.want(200, n.ask(phone, "POST", "/api/host/action", cookie(c.Value), own))
	n.want(403, n.ask(phone, "POST", "/api/host/action", cookie(c.Value), header("Origin", "http://evil.example")))
	// The key in a link works on /host only.
	n.want(403, n.ask(phone, "POST", "/api/host/action?key="+n.key))
}

func TestWrongKeysAreLimitedPerAddress(t *testing.T) {
	t.Parallel()
	n := newNetwork(t)
	for range 50 { // no key at all is not a guess
		n.want(403, n.ask(kid, "GET", "/host"))
	}
	resp := n.ask(kid, "GET", "/host?key=")
	n.want(403, resp)
	if c := resp.Cookies(); len(c) != 1 || c[0].MaxAge >= 0 {
		t.Errorf("a wrong key should clear the cookie, got %+v", c)
	}
	for range 9 {
		n.want(403, n.ask(kid, "GET", "/host?key=guess"))
	}
	n.want(429, n.ask(kid, "GET", "/host?key=guess"))
	n.want(429, n.ask(kid, "GET", "/api/host/events", cookie("guess")))
	n.want(303, n.ask(phone, "GET", "/host?key="+n.key)) // others are not held up
	n.want(200, n.ask(kid, "GET", "/room"))
}

func TestRoomIsOpenAndNeverLeaks(t *testing.T) {
	t.Parallel()
	n := newNetwork(t)
	n.want(200, n.ask("127.0.0.1:50000", "POST", "/api/host/action", here))
	for _, path := range []string{"/room", "/static/a.js", "/api/room/events"} {
		resp := n.ask(kid, "GET", path)
		n.want(200, resp)
		body := new(strings.Builder)
		resp.Write(body)
		for _, private := range []string{"SECRET-", "balance", "no_prize", "min_bid", n.key} {
			if strings.Contains(body.String(), private) {
				t.Errorf("%s holds %q", path, private)
			}
		}
	}
}

func TestUnknownHostHeaders(t *testing.T) {
	t.Parallel()
	n := newNetwork(t)
	host := func(h string) func(*http.Request) { return func(r *http.Request) { r.Host = h } }
	for h, want := range map[string]int{
		laptop: 200, "192.168.50.14": 421, "192.168.50.14:80": 421, "192.168.50.15:8080": 421,
		"evil.example:8080": 421, "localhost:8080": 421, "": 421,
	} {
		if got := n.ask(kid, "GET", "/room", host(h)).StatusCode; got != want {
			t.Errorf("from the network, Host %q: got %d, want %d", h, got, want)
		}
	}
	for h, want := range map[string]int{"127.0.0.1:8080": 200, "localhost:8080": 200, "evil.example:8080": 421} {
		if got := n.ask("127.0.0.1:50000", "GET", "/host", host(h)).StatusCode; got != want {
			t.Errorf("from the laptop, Host %q: got %d, want %d", h, got, want)
		}
	}
}

func TestHostKeyFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "host.key")
	at := netip.MustParseAddrPort(laptop)
	first, err := server.LoadHostKey(path)
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode is %v", info.Mode())
	}
	again, err := server.LoadHostKey(path)
	if err != nil || again.Link(at) != first.Link(at) {
		t.Errorf("a restart changed the key (%v)", err)
	}
	other, _ := server.LoadHostKey(filepath.Join(t.TempDir(), "host.key"))
	if other.Link(at) == first.Link(at) {
		t.Error("two keys are the same")
	}
	os.WriteFile(path, []byte("short\n"), 0o600)
	if _, err := server.LoadHostKey(path); err == nil {
		t.Error("a damaged key file was accepted")
	}
}

// Without -phone there is no key, and an empty guess must not match it.
func TestNoKeyOpensNothing(t *testing.T) {
	t.Parallel()
	n := newNetwork(t)
	n.handler = server.Handler(newQuietAuction(t), fstest.MapFS{}, server.Access{})
	n.want(403, n.ask(kid, "GET", "/host?key="))
	n.want(403, n.ask(kid, "GET", "/api/host/events", cookie("")))
}

func newQuietAuction(t *testing.T) *server.Auction {
	l, _, err := eventlog.Open[auction.Event](filepath.Join(t.TempDir(), "a.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	a, err := server.New(l, nil, server.Setup{Players: auctiontest.Guests(t), Prizes: prizes(t)}, func() int64 { return 1 })
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestPhoneRecovery(t *testing.T) {
	n := newNetwork(t)
	paste := func(value string) func(*http.Request) {
		return func(r *http.Request) {
			body := url.Values{"key": {value}}.Encode()
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Body = io.NopCloser(strings.NewReader(body))
			r.ContentLength = int64(len(body))
		}
	}
	foreign := header("Origin", "http://other.example")
	checkPage := func(resp *http.Response, status int, text string) {
		t.Helper()
		n.want(status, resp)
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(body), text) || strings.Contains(string(body), n.key) {
			t.Fatal("unexpected sign-in page")
		}
	}
	checkPage(n.ask(phone, "GET", "/host"), 403, "This phone is not signed in yet")
	for _, value := range []string{"  " + n.key + " ", "http://" + laptop + "/host?key=" + n.key} {
		resp := n.ask(phone, "POST", "/host", own, paste(value))
		n.want(303, resp)
		if resp.Header.Get("Location") != "/host" || len(resp.Cookies()) != 1 || resp.Cookies()[0].Value != n.key {
			t.Fatal("recovery failed")
		}
	}
	for _, path := range []string{"/host", "/api/host/action", "/api/mic"} {
		resp := n.ask(phone, "POST", path, foreign, cookie(n.key), paste(n.key))
		n.want(403, resp)
		if len(resp.Cookies()) != 0 {
			t.Fatal("foreign POST changed cookie")
		}
	}
	// All login methods draw from the same address-specific allowance.
	checkPage(n.ask(phone, "POST", "/host?key="+n.key, own, paste("wrong")), 403, "That key is not right")
	for range 9 {
		n.want(403, n.ask(phone, "GET", "/host?key=wrong"))
	}
	checkPage(n.ask(phone, "POST", "/host", own, paste(n.key)), 429, "Too many wrong keys")
	n.want(303, n.ask(kid, "POST", "/host", own, paste(n.key)))
}

// A container sees every request to its published port come from one address, and
// some container programs even use 127.0.0.1. None of them may count as local.
func TestPublishedPortTrustsNobody(t *testing.T) {
	t.Parallel()
	const mac, wifi = "127.0.0.1:8080", "192.168.50.14:8080"
	published, err := server.ParsePublished(mac + ", " + wifi)
	if err != nil {
		t.Fatal(err)
	}
	key, err := server.LoadHostKey(filepath.Join(t.TempDir(), "host.key"))
	if err != nil {
		t.Fatal(err)
	}
	link := key.Link(published[0])
	_, secret, _ := strings.Cut(link, "key=")
	a := newQuietAuction(t)
	if err := a.EnableMic("http://127.0.0.1:9", ""); err != nil {
		t.Fatal(err)
	}
	n := &network{t, server.Handler(a, fstest.MapFS{"host.html": {Data: []byte("HOST")}, "room.html": {Data: []byte("ROOM")}}, server.Access{Key: key, Published: published}), secret}
	at := func(host string) func(*http.Request) { return func(r *http.Request) { r.Host = host } }
	page := func(r *http.Request) { r.Header.Set("X-Mic-Page", "tv") }
	for _, from := range []string{"127.0.0.1:50000", "10.88.0.1:50000", "[::1]:50000"} {
		for _, host := range []string{mac, wifi, "localhost:8080"} {
			n.want(403, n.ask(from, "GET", "/host", at(host)))
			n.want(403, n.ask(from, "GET", "/api/host/events", at(host)))
			n.want(403, n.ask(from, "POST", "/api/host/action", at(host)))
			n.want(403, n.ask(from, "GET", "/api/mic", at(host), page))
			n.want(403, n.ask(from, "POST", "/api/room/speaking", at(host)))
			n.want(200, n.ask(from, "GET", "/room", at(host)))
			n.want(200, n.ask(from, "GET", "/host", at(host), cookie(secret)))
			n.want(204, n.ask(from, "GET", "/api/mic", at(host), page, cookie(secret)))
		}
		for _, host := range []string{"evil.example:8080", "127.0.0.1:9999", "192.168.50.15:8080", "[bad", ""} {
			n.want(421, n.ask(from, "GET", "/room", at(host), cookie(secret)))
		}
	}
	// A stranger's wrong keys come from the same address as the host's phone.
	for range 30 {
		n.want(403, n.ask("10.88.0.1:1", "GET", "/host?key=wrong", at(wifi)))
	}
	n.want(200, n.ask("10.88.0.1:2", "GET", "/host", at(wifi), cookie(secret)))
	for path, want := range map[string]string{"/host?key=" + secret: "/host", strings.TrimPrefix(key.RoomLink(published[0]), "http://"+mac): "/room", "/host?open=http://evil.example&key=" + secret: "/host"} {
		if got := n.ask("10.88.0.1:3", "GET", path, at(mac)).Header.Get("Location"); got != want {
			t.Errorf("%s goes to %q", path, got)
		}
	}
	if _, err := server.ParsePublished("mac.local:8080"); err == nil {
		t.Error("accepted a name")
	}
}
