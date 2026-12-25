package voice

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// The proxy variables are read once per process, so this is the only test of them.
func TestSpeechServerIgnoresProxies(t *testing.T) {
	proxied := false
	proxy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { proxied = true }))
	defer proxy.Close()
	t.Setenv("HTTP_PROXY", proxy.URL)
	out := filepath.Join(t.TempDir(), "a.wav")
	if err := (SpeechServer{URL: "http://speech.invalid:9931"}).Generate("Sold to Nora", out); err == nil || proxied {
		t.Fatalf("went through the proxy: %v, error %v", proxied, err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("a clip was made")
	}
}
