package listen

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClient(t *testing.T) {
	for _, url := range []string{"https://localhost:80", "http://example.org:80", "http://127.0.0.1", "http://user@localhost:80", "http://localhost:80/path", "http://localhost:80?x"} {
		if _, err := NewClient(url, "m", ""); err == nil {
			t.Error(url)
		}
	}
	for _, body := range []string{`{"text":" thirty "}`, `{}`, `{"text":null}`, strings.Repeat(" ", 65536) + `{"text":"x"}`, "redirect"} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "POST" || r.URL.Path != "/v1/audio/transcriptions" || r.FormValue("model") != "m" {
				t.Error("bad request")
			}
			f, h, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				return
			}
			defer f.Close()
			b, _ := io.ReadAll(f)
			if string(b) != "wav" || h.Header.Get("Content-Type") != "audio/wav" {
				t.Error("bad upload")
			}
			if body == "redirect" {
				http.Redirect(w, r, "/unexpected", 307)
				return
			}
			io.WriteString(w, body)
		}))
		c, err := NewClient(s.URL, "m", "")
		if err != nil {
			t.Fatal(err)
		}
		got, err := c.Transcribe(t.Context(), []byte("wav"))
		s.Close()
		if strings.Contains(body, "thirty") {
			if got != "thirty" || err != nil {
				t.Fatal(got, err)
			}
		} else if err == nil {
			t.Error("accepted invalid response")
		}
	}
}

// Recordings of people go to this address, so it must be on this computer.
func TestSpeechURL(t *testing.T) {
	const podman = "host.containers.internal"
	for _, ok := range [][2]string{{"http://127.0.0.1:9931", ""}, {"http://localhost:9931/", ""}, {"http://[::1]:9931", ""}, {"http://" + podman + ":9931", podman}, {"http://127.0.0.1:9931", podman}, {"http://host.docker.internal:9931", "host.docker.internal"}} {
		if _, err := SpeechURL(ok[0], ok[1]); err != nil {
			t.Errorf("%v: %v", ok, err)
		}
	}
	for _, bad := range [][2]string{{"http://" + podman + ":9931", ""}, {"http://host.docker.internal:9931", podman}, {"http://192.168.50.4:9931", "192.168.50.4"}, {"http://speech.example:9931", "speech.example"},
		{"http://speech.example:9931", podman}, {"https://" + podman + ":9931", podman}, {"http://" + podman, podman}, {"http://user@" + podman + ":9931", podman}, {"http://" + podman + ".evil.example:9931", podman}} {
		if got, err := SpeechURL(bad[0], bad[1]); err == nil {
			t.Errorf("%v: accepted as %s", bad, got)
		}
	}
}
