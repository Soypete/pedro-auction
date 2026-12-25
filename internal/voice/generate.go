package voice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// The clean-up and the call follow github.com/Soypete/pedro-talk. The files come
// from scripts/speech.sh.
const (
	revision  = "lfm3-audio-2b-02355c1a"
	model     = "LFM3-Audio-2B-Q4_K_M.gguf"
	projector = "mmproj-LFM3-Audio-2B-Q8_0.gguf"
	speaker   = "male"

	generateTimeout = 30 * time.Second
	maxClip         = 16 << 20
)

type Generator interface{ Generate(text, out string) error }

type LlamaTTS struct{}

// SpeechServer makes clips with the llama.cpp server that also transcribes, for
// a container, which cannot run llama-tts on the Mac's GPU. The voice is the same.
type SpeechServer struct{ URL string }

func (s SpeechServer) Generate(text, out string) error {
	if text = clean(text); text == "" {
		return errors.New("nothing to say")
	}
	body, err := json.Marshal(map[string]string{"input": text, "voice": speaker, "response_format": "wav"})
	if err != nil {
		return err
	}
	// No proxy: what is said, names too, goes to this server and nowhere else.
	client := http.Client{Timeout: generateTimeout, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Post(s.URL+"/v1/audio/speech", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("speech server: HTTP %d", res.StatusCode)
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(res.Body, maxClip))
	return errors.Join(err, f.Close())
}

func clean(text string) string {
	s := strings.Join(strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	r := []rune(strings.TrimLeft(s, " -"))
	return string(r[:min(len(r), 512)])
}

// modelDir is where scripts/speech.sh keeps the speech model.
func modelDir() (string, error) {
	if dir := os.Getenv("SPEECH_MODEL_DIR"); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".cache", "candy-auctioneer", revision), err
}

// Installed says whether LlamaTTS can work here.
func Installed() bool {
	dir, err := modelDir()
	if err != nil {
		return false
	}
	for _, name := range []string{model, projector} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			return false
		}
	}
	_, err = exec.LookPath("llama-tts")
	return err == nil
}

func (LlamaTTS) Generate(text, out string) error {
	text = clean(text)
	if text == "" {
		return errors.New("nothing to say")
	}
	dir, err := modelDir()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), generateTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "llama-tts", "-m", filepath.Join(dir, model), "-mm", filepath.Join(dir, projector), "--tts-voice", speaker, "-p", text, "-o", out)
	err = cmd.Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
