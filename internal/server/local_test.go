package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
)

// localRequest is a request from this computer, as a real server would see it.
func localRequest(method, path string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, "http://127.0.0.1"+path, body)
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Origin", "http://127.0.0.1") // as a browser does
	local := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 80}
	return r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, net.Addr(local)))
}
