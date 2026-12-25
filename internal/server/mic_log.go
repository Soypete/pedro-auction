package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"syscall"
	"time"
)

// A diagnostic contains only measurements, roster IDs or a fixed error code.
// In particular, never include a transcript, server response or raw error.
type micDiagnostic struct {
	at      time.Time
	clipMS  int
	elapsed time.Duration
	result  string
}

func micResult(ids []string, err error) string {
	if err != nil {
		var network net.Error
		switch {
		case errors.Is(err, context.Canceled):
			return "error=canceled"
		case errors.As(err, &network) && network.Timeout():
			return "error=timeout"
		case errors.As(err, &network):
			return "error=connection"
		default:
			return "error=transcription"
		}
	}
	if len(ids) == 0 {
		return "no-name"
	}
	return strings.Join(ids, ",")
}

func (d *micDiagnostic) record() {
	if err := d.append(); err != nil {
		log.Print("Could not append microphone diagnostics to data/mic.log")
	}
}

func (d *micDiagnostic) append() error {
	if err := os.MkdirAll("data", 0700); err != nil {
		return err
	}
	f, err := os.OpenFile("data/mic.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Chmod(0600); err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "%s clip_ms=%d transcription_ms=%d %s\n", d.at.Format(time.RFC3339Nano), d.clipMS, d.elapsed.Milliseconds(), d.result)
	return err
}
