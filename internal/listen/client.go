package listen

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	endpoint, model string
	http            *http.Client
}

// containerHosts are the names containers have for the computer they run on.
var containerHosts = []string{"host.containers.internal", "host.docker.internal"}

// SpeechURL checks the address of the speech server, which gets recordings of
// people. It must be on this computer: a loopback address or, only if the app
// was told that it runs in a container, that container's name for the computer.
func SpeechURL(base, containerHost string) (string, error) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" || u.User != nil || strings.ContainsAny(base, "?#") || (u.Path != "" && u.Path != "/") {
		return "", errors.New("expected http://loopback:port")
	}
	host := u.Hostname()
	if host == "localhost" {
		host = "127.0.0.1"
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil || port == 0 {
		return "", errors.New("expected a port")
	}
	if containerHost != "" && !slices.Contains(containerHosts, containerHost) {
		return "", fmt.Errorf("%q is not a container's name for its host", containerHost)
	}
	if !net.ParseIP(host).IsLoopback() && (containerHost == "" || host != containerHost) {
		return "", errors.New("expected loopback address and port")
	}
	return "http://" + net.JoinHostPort(host, u.Port()), nil
}

func NewClient(base, model, containerHost string) (*Client, error) {
	server, err := SpeechURL(base, containerHost)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(model) == "" || len(model) > 128 {
		return nil, errors.New("invalid model")
	}
	return &Client{server + "/v1/audio/transcriptions", model, &http.Client{
		Timeout:       5 * time.Second,
		Transport:     &http.Transport{},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (c *Client) Transcribe(ctx context.Context, wav []byte) (string, error) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if err := w.WriteField("model", c.model); err != nil {
		return "", err
	}
	file, err := w.CreatePart(textproto.MIMEHeader{"Content-Disposition": {`form-data; name="file"; filename="segment.wav"`}, "Content-Type": {"audio/wav"}})
	if err != nil {
		return "", err
	}
	if _, err = file.Write(wav); err != nil {
		return "", err
	}
	if err = w.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("transcription status %d", resp.StatusCode)
	}
	const limit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return "", err
	}
	var reply struct{ Text *string }
	if len(data) > limit || json.Unmarshal(data, &reply) != nil || reply.Text == nil {
		return "", errors.New("invalid transcription response")
	}
	return strings.TrimSpace(*reply.Text), nil
}
