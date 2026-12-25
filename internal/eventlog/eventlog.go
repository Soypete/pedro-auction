// Package eventlog is an append-only file of JSON lines, one per event. An event
// is on disk (fsync) before Append returns, and only one process can hold a log.
package eventlog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// ErrLocked means another process (or another Log) already holds the file.
var ErrLocked = errors.New("event log is in use by another process")

// Log is an open, locked event log. It is not safe for concurrent use.
type Log[T any] struct {
	f      *os.File
	size   int64 // bytes known to be complete lines on disk
	broken error // set when the file could not be put back in a good state
}

// Open opens or creates the log at path, locks it, and returns the events it
// already holds. A last line without its newline was cut off by a crash before
// it was acknowledged: it is dropped and truncated. Any other bad line is an
// error, and the file is left untouched.
func Open[T any](path string) (*Log[T], []T, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, nil, err
	}
	l := &Log[T]{f: f}
	events, err := l.load(dir)
	if err != nil {
		f.Close()
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	return l, events, nil
}

func (l *Log[T]) load(dir string) ([]T, error) {
	if err := lock(l.f); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(l.f)
	if err != nil {
		return nil, err
	}
	whole := data[:bytes.LastIndexByte(data, '\n')+1]
	events, err := decode[T](whole)
	if err != nil {
		return nil, err
	}
	l.size = int64(len(whole))
	if len(whole) < len(data) {
		if err := l.rollback(); err != nil {
			return nil, fmt.Errorf("drop torn last line: %w", err)
		}
	}
	return events, syncDir(dir)
}

func decode[T any](whole []byte) ([]T, error) {
	var events []T
	for n, rest := 1, whole; len(rest) > 0; n++ {
		var line []byte
		line, rest, _ = bytes.Cut(rest, []byte{'\n'})
		var ev T
		if err := json.Unmarshal(line, &ev); err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}
		events = append(events, ev)
	}
	return events, nil
}

// Inspect runs fn under the log lock without creating, repairing or appending
// to the file. As on startup, only newline-terminated records count.
func Inspect[T any](path string, fn func([]T) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := lock(f); err != nil {
		return err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	events, err := decode[T](data[:bytes.LastIndexByte(data, '\n')+1])
	if err != nil {
		return err
	}
	return fn(events)
}

// Archive moves an existing log aside to a backup next to it, named after now,
// and returns the backup's path, or "" when there is no log. It never overwrites
// a file, and refuses a log that is in use. The log's lines are not checked, so
// a damaged one can be moved aside too.
// Optional companion files move under the same lock with the same suffix.
func Archive(path string, now time.Time, companions ...string) (string, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer f.Close() // releases the lock
	if err := lock(f); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	suffix := "." + now.Format("20060102-150405") + ".bak"
	var originals []string
	for _, src := range append(companions, path) {
		info, err := os.Lstat(src)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("cannot archive non-regular file %s", src)
		}
		if _, err := os.Lstat(src + suffix); !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("backup %s is already there", src+suffix)
		}
		originals = append(originals, src)
	}
	// Move the log last so a failed companion rename cannot start a new auction.
	for i, src := range originals {
		if err := os.Rename(src, src+suffix); err != nil {
			for _, prev := range originals[:i] {
				err = errors.Join(err, os.Rename(prev+suffix, prev))
			}
			return "", err
		}
	}
	return path + suffix, syncDir(filepath.Dir(path))
}

func lock(f *os.File) error {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return ErrLocked
	}
	if err != nil {
		return fmt.Errorf("lock: %w", err)
	}
	return nil
}

// Append writes the events in order and returns once they are on disk. On an
// error none of them count: the file is cut back to where it was. If even that
// fails, every later Append fails too.
func (l *Log[T]) Append(events ...T) error {
	if l.broken != nil {
		return l.broken
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf) // Encode ends each value with a newline
	for _, ev := range events {
		if err := enc.Encode(ev); err != nil {
			return err
		}
	}
	_, err := l.f.Write(buf.Bytes())
	if err == nil {
		err = l.f.Sync()
	}
	if err != nil {
		if rerr := l.rollback(); rerr != nil {
			l.broken = fmt.Errorf("event log is unusable: %w", errors.Join(err, rerr))
			return l.broken
		}
		return err
	}
	l.size += int64(buf.Len())
	return nil
}

// rollback cuts the file back to its last complete event.
func (l *Log[T]) rollback() error {
	if err := l.f.Truncate(l.size); err != nil {
		return err
	}
	return l.f.Sync()
}

// Close releases the lock and closes the file.
func (l *Log[T]) Close() error { return l.f.Close() }

// syncDir makes a newly created file's directory entry durable.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
