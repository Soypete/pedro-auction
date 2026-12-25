package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	hostKeyBytes = 16 // 128 bits
	hostCookie   = "candy_host"
	cookieLife   = 7 * 24 * time.Hour
	triesAllowed = 10 // wrong keys per address and window
	triesWindow  = time.Minute
)

// HostKey lets a phone use the host page. The zero HostKey opens nothing, so
// only the laptop itself can be the host.
type HostKey struct{ secret string }

// LoadHostKey reads the key at path, or makes a new one there on first use. The
// key outlives a restart, so a phone stays logged in.
func LoadHostKey(path string) (HostKey, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return createHostKey(path)
	}
	if err != nil {
		return HostKey{}, err
	}
	secret := strings.TrimSpace(string(data))
	if raw, err := base64.RawURLEncoding.DecodeString(secret); err != nil || len(raw) != hostKeyBytes {
		return HostKey{}, fmt.Errorf("%s does not hold a host key; move it away to get a new one", path)
	}
	return HostKey{secret}, os.Chmod(path, 0o600)
}

func createHostKey(path string) (HostKey, error) {
	raw := make([]byte, hostKeyBytes)
	rand.Read(raw) // never fails: it ends the program instead
	secret := base64.RawURLEncoding.EncodeToString(raw)
	// Written aside and renamed, so a crash cannot leave half a key.
	f, err := os.CreateTemp(filepath.Dir(path), ".host.key-*") // mode 0600
	if err != nil {
		return HostKey{}, err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(secret + "\n")
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return HostKey{}, err
	}
	return HostKey{secret}, os.Rename(f.Name(), path)
}

// Link is the address that logs a phone in at addr.
func (k HostKey) Link(addr netip.AddrPort) string {
	return "http://" + addr.String() + "/host?key=" + k.secret
}

// RoomLink signs in the TV page at addr, so that it may use the microphone.
func (k HostKey) RoomLink(addr netip.AddrPort) string { return k.Link(addr) + "&open=room" }

func (k HostKey) matches(try string) bool {
	return k.secret != "" && subtle.ConstantTimeCompare([]byte(try), []byte(k.secret)) == 1
}

// Access says who may do what.
type Access struct {
	Key HostKey
	// Published lists the addresses people open when a container publishes this
	// port, such as 127.0.0.1:8080 on the Mac. The container then sees every
	// request, from the Mac and from the Wi-Fi alike, come from one address of its
	// own network, or even from 127.0.0.1. So with any address here nobody counts as "this
	// computer": the host page and the microphone always need the key.
	Published []netip.AddrPort
}

// ParsePublished reads a comma-separated list of address:port.
func ParsePublished(list string) ([]netip.AddrPort, error) {
	var all []netip.AddrPort
	for part := range strings.SplitSeq(list, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		addr, err := netip.ParseAddrPort(part)
		if err != nil {
			return nil, err
		}
		all = append(all, addr)
	}
	return all, nil
}

// local says whether a request comes from the computer the auction runs on.
func (c Access) local(r *http.Request) bool {
	from, err := netip.ParseAddrPort(r.RemoteAddr)
	return err == nil && len(c.Published) == 0 && from.Addr().Unmap().IsLoopback()
}

func (c Access) signedIn(r *http.Request) bool {
	cookie, err := r.Cookie(hostCookie)
	return err == nil && c.Key.matches(cookie.Value)
}

// laptopOnly keeps the microphone and its helpers to the TV page on this
// computer. Through a published port that page signs in with the key instead.
func (c Access) laptopOnly(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !c.local(r) && (len(c.Published) == 0 || !c.signedIn(r)) {
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next(w, r)
	})
}

// hostOnly lets through requests from this computer, and from others only with
// the key. /host?key=... trades a right key for a cookie.
func (c Access) hostOnly(next http.Handler) http.Handler {
	key := c.Key
	tries := &failedTries{until: map[netip.Addr]time.Time{}, count: map[netip.Addr]int{}}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		from, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil {
			forbidden(w, http.StatusForbidden, "Open the phone link from the laptop or paste it below.")
			return
		}
		addr := from.Addr().Unmap()
		if c.local(r) {
			next.ServeHTTP(w, r)
			return
		}
		// Behind a published port everybody shares one address, so a stranger's
		// wrong keys must not lock out the host. The key is too long to guess.
		if len(c.Published) == 0 && tries.blocked(addr, time.Now()) {
			forbidden(w, http.StatusTooManyRequests, "Too many wrong keys. Wait a minute and try again.")
			return
		}

		query := r.URL.Query()
		form := r.Method == http.MethodPost && r.URL.Path == "/host"
		login := r.Method == http.MethodGet && r.URL.Path == "/host" && query.Has("key")
		try := query.Get("key")
		if form {
			r.Body = http.MaxBytesReader(w, r.Body, maxAction)
			try = ""
			if r.ParseForm() == nil {
				try = strings.TrimSpace(r.PostForm.Get("key"))
				// Read only the key. Never fetch a pasted URL or redirect to it.
				if link, err := url.Parse(try); err == nil && link.Path == "/host" && link.RawQuery != "" {
					try = link.Query().Get("key")
				}
			}
		} else if !login {
			c, err := r.Cookie(hostCookie)
			if err != nil {
				forbidden(w, http.StatusForbidden, "Open the phone link from the laptop or paste it below.")
				return
			}
			try = c.Value
		}
		if !key.matches(try) {
			tries.add(addr, time.Now())
			// Forget a stale cookie, or the page would keep retrying it until blocked.
			setHostCookie(w, "", -1)
			forbidden(w, http.StatusForbidden, "That key is not right. Scan the code on the laptop again.")
			return
		}
		if login || form {
			setHostCookie(w, key.secret, int(cookieLife.Seconds()))
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Referrer-Policy", "no-referrer")
			page := "/host"
			if login && query.Get("open") == "room" {
				page = "/room"
			}
			http.Redirect(w, r, page, http.StatusSeeOther)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func setHostCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: hostCookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})
}

func forbidden(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "origin")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
	w.WriteHeader(status)
	fmt.Fprint(w, `<!doctype html>
<html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Phone sign-in · Candy Auctioneer</title>
<style>
*{box-sizing:border-box}
body{margin:0;background:#311738;color:white;font:1.125rem/1.4 system-ui,sans-serif}
main{max-width:28rem;margin:auto;padding:clamp(1.25rem,6vw,2rem)}
h1{font-size:2rem;line-height:1.12}
a{color:#8ceafa}
button,.retry,input{display:block;width:100%;font:inherit;padding:.8rem;border:0;border-radius:.7rem;margin:.5rem 0}
button,.retry{text-align:center;font-weight:700;color:#311738;background:#97edb1;cursor:pointer;text-decoration:none}
.retry{background:#8ceafa}
form{margin:1.6rem 0}
</style>
<main>
<h1>This phone is not signed in yet</h1>
<p>`, html.EscapeString(message), `</p>
<a class="retry" href="/host">Try again</a>
<form method="post" action="/host">
<label for="key">Paste the key or the whole phone link</label>
<input id="key" name="key" type="password" autocomplete="off" autocapitalize="none" spellcheck="false" required maxlength="2048">
<button type="submit">Sign in</button>
</form>
<a href="/room">Watch the auction</a>
</main></html>`)
}

// failedTries counts wrong keys per address in windows of triesWindow.
type failedTries struct {
	mu    sync.Mutex
	until map[netip.Addr]time.Time // end of the address's window
	count map[netip.Addr]int
}

func (f *failedTries) blocked(a netip.Addr, now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.count[a] >= triesAllowed && now.Before(f.until[a])
}

func (f *failedTries) add(a netip.Addr, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for old, until := range f.until {
		if !now.Before(until) {
			delete(f.until, old)
			delete(f.count, old)
		}
	}
	if f.count[a] == 0 {
		f.until[a] = now.Add(triesWindow)
	}
	f.count[a]++
}

// knownHost refuses requests whose Host header is not the address they came in
// on. A web page elsewhere can point its own name at this computer (DNS
// rebinding), but it cannot make the browser send our address as the Host.
func (c Access) knownHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(c.Published) > 0 && !isPublished(c.Published, r.Host) || len(c.Published) == 0 && !hostMatches(r.Context(), r.Host) {
			http.Error(w, "Unknown host. Use the address the laptop shows.", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isPublished(all []netip.AddrPort, hostHeader string) bool {
	name, port, err := net.SplitHostPort(hostHeader)
	if err != nil {
		name, port = strings.Trim(hostHeader, "[]"), "80"
	}
	if strings.EqualFold(name, "localhost") {
		name = "127.0.0.1"
	}
	asked, err := netip.ParseAddrPort(net.JoinHostPort(name, port))
	return err == nil && slices.Contains(all, asked)
}

func hostMatches(ctx context.Context, hostHeader string) bool {
	tcp, ok := ctx.Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !ok {
		return false
	}
	local := tcp.AddrPort()
	name, port, err := net.SplitHostPort(hostHeader)
	if err != nil {
		name, port = strings.Trim(hostHeader, "[]"), "80"
	}
	if port != strconv.Itoa(int(local.Port())) {
		return false
	}
	addr := local.Addr().Unmap()
	if strings.EqualFold(name, "localhost") {
		return addr.IsLoopback()
	}
	asked, err := netip.ParseAddr(name)
	return err == nil && asked.Unmap() == addr
}
