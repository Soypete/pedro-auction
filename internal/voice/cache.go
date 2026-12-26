package voice

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Disk version of PhraseCache from pedro-talk/src/pedro_voice/speech.py.
// The zero value supports playback without a generator or model installed.
type Cache struct {
	Dir       string
	Generator Generator
}

func (c Cache) path(line Line) string {
	dir := c.Dir
	if dir == "" {
		dir = "cache/voice"
	}
	hash := sha256.Sum256([]byte(revision + "/" + model + "/" + projector + "\x00" + speaker + "\x00" + clean(line.Text)))
	return filepath.Join(dir, fmt.Sprintf("%x.wav", hash))
}

func (c Cache) Path(line Line) (string, bool) {
	p := c.path(line)
	if checkWAV(p) != nil {
		return "", false
	}
	return p, true
}

// Ensure returns true only when a new clip was published.
func (c Cache) Ensure(line Line) (bool, error) {
	if _, ok := c.Path(line); ok {
		return false, nil
	}
	if c.Generator == nil {
		return false, errors.New("missing voice generator")
	}
	p := c.path(line)
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return false, err
	}
	f, err := os.CreateTemp(dir, ".speech-*.wav")
	if err != nil {
		return false, err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err = f.Close(); err != nil {
		return false, err
	}
	if err = c.Generator.Generate(clean(line.Text), tmp); err != nil {
		return false, err
	}
	if err = checkWAV(tmp); err != nil {
		return false, err
	}
	if err = os.Rename(tmp, p); err != nil {
		return false, err
	}
	return true, nil
}

// Clip makes a line's clip if it is not there yet, and says how long it plays.
func (c Cache) Clip(line Line) (path string, length time.Duration, err error) {
	if _, err = c.Ensure(line); err != nil {
		return "", 0, err
	}
	path = c.path(line)
	err = inspectWAV(path, &length)
	return path, length, err
}

// Extend pedro-talk's check_wav with RIFF chunk bounds and duration.
// Read headers only, so playback lookups don't load the samples.
func checkWAV(path string) error { return inspectWAV(path, nil) }

func inspectWAV(path string, duration *time.Duration) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	size := info.Size()
	bad := errors.New("invalid or truncated WAV")
	var b [16]byte
	u32 := func(offset int) int64 { return int64(binary.LittleEndian.Uint32(b[offset:])) }
	u16 := func(offset int) int64 { return int64(binary.LittleEndian.Uint16(b[offset:])) }
	if !info.Mode().IsRegular() || size < 44 || size > 32<<20 {
		return bad
	}
	if _, err = io.ReadFull(f, b[:12]); err != nil || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" || u32(4)+8 != size {
		return bad
	}
	var rate, align, data int64
	for pos := int64(12); pos < size; {
		if _, err = f.ReadAt(b[:8], pos); err != nil {
			return bad
		}
		n := u32(4)
		pos += 8
		if pos+n+n%2 > size {
			return bad
		}
		switch string(b[:4]) {
		case "fmt ":
			if rate != 0 || n < 16 {
				return bad
			}
			if _, err = f.ReadAt(b[:], pos); err != nil {
				return bad
			}
			format, channels, bits := u16(0), u16(2), u16(14)
			rate, align = u32(4), u16(12)
			pcm := format == 1 && (bits == 8 || bits == 16 || bits == 24 || bits == 32)
			if !pcm && !(format == 3 && bits == 32) {
				return bad
			}
			if channels == 0 || rate == 0 || align != channels*bits/8 || u32(8) != rate*align {
				return bad
			}
		case "data":
			if data != 0 || align == 0 || n%align != 0 || n == 0 {
				return bad
			}
			data = n
		}
		pos += n + n%2
	}
	if data == 0 {
		return bad
	}
	if duration != nil {
		*duration = time.Duration(data) * time.Second / time.Duration(rate*align)
	}
	if data*10 < 3*rate*align || data > 20*rate*align {
		return errors.New("WAV duration outside 0.3 to 20 seconds")
	}
	return nil
}
