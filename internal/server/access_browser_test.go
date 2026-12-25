package server_test

import (
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Soypete/pedro-auction/internal/server"
	"github.com/Soypete/pedro-auction/web"
)

// Run with CHROME_BIN set to a Chromium executable. Keep the listener on
// loopback but simulate a phone peer so the local host exemption cannot apply.
func TestPhoneBrowser(t *testing.T) {
	if os.Getenv("CHROME_BIN") == "" {
		t.Skip("set CHROME_BIN for browser tests")
	}
	dir := t.TempDir()
	key, err := server.LoadHostKey(filepath.Join(dir, "host.key"))
	if err != nil {
		t.Fatal(err)
	}
	static, err := fs.Sub(web.Static, "static")
	if err != nil {
		t.Fatal(err)
	}
	h := server.Handler(newQuietAuction(t), static, server.Access{Key: key})
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = phone
		h.ServeHTTP(w, r)
	}))
	defer app.Close()
	link := key.Link(netip.MustParseAddrPort(app.Listener.Addr().String()))
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<a href="%s">Sign in</a>`, link)
	}))
	defer other.Close()
	cmd := exec.Command("node", "../../scripts/phone_test.mjs", strings.Replace(other.URL, "127.0.0.1", "localhost", 1), dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	} else {
		t.Log(string(out))
	}
}
