package banter

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Soypete/pedro-auction/internal/voice"
)

type source func(context.Context, PublicState) ([]string, error)

func (f source) Lines(ctx context.Context, s PublicState) ([]string, error) { return f(ctx, s) }

type generator func(string, string) error

func (f generator) Generate(line, path string) error { return f(line, path) }

var current = PublicState{LotNumber: 1, LotName: "Rocket"}
var next = PublicState{LotNumber: 2, LotName: "Comet"}

func TestPool(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		calls, made := 0, 0
		src := source(func(_ context.Context, s PublicState) ([]string, error) {
			calls++
			if s == next {
				return []string{"Comet parade!"}, nil
			}
			return []string{"Nora!", "Fudge!", "Rocket!", "ROCKET.", "Zoom!", "Yum!", "Crunch!"}, nil
		})
		g := generator(func(line, path string) error {
			made++
			b := make([]byte, 8044)
			copy(b, "RIFF")
			copy(b[8:], "WAVEfmt ")
			copy(b[36:], "data")
			for i, v := range map[int]uint32{4: 8036, 16: 16, 20: 65537, 24: 8000, 28: 16000, 32: 1048578, 40: 8000} {
				binary.LittleEndian.PutUint32(b[i:], v)
			}
			return os.WriteFile(path, b, 0600)
		})
		p := New(ctx, Config{Source: src, Cache: voice.Cache{Dir: dir, Generator: g}, PlayerNames: []string{"Nora"}})
		synctest.Wait()
		if calls != 0 {
			t.Fatal("enabled on startup")
		}
		p.Update(current, next, []string{"Fudge"})
		synctest.Wait()
		if calls != 2 || made != 4 {
			t.Fatal(calls, made)
		}
		p.mu.Lock()
		_, hit := p.Take(1)
		p.mu.Unlock()
		if hit {
			t.Fatal("contended take")
		}
		paths := map[string]bool{}
		for _, lot := range []int{1, 1, 1, 2} {
			path, ok := p.Take(lot)
			if !ok || paths[path] {
				t.Fatal(lot, path)
			}
			if _, err := os.Stat(path); err != nil {
				t.Fatal(err)
			}
			paths[path] = true
			synctest.Wait()
		}
		if made != 5 {
			t.Fatal(made)
		}
		p.Disable()
		synctest.Wait()
		before := calls
		time.Sleep(time.Minute)
		if _, ok := p.Take(1); ok || calls != before {
			t.Fatal("disabled pool active")
		}
	})
}

func TestSourceFailures(t *testing.T) {
	for _, mode := range []string{"error", "panic", "timeout", "hang", "generator"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var count atomic.Int32
				release := make(chan struct{})
				defer close(release)
				src := source(func(ctx context.Context, _ PublicState) ([]string, error) {
					count.Add(1)
					switch mode {
					case "panic":
						panic("bad source")
					case "timeout":
						<-ctx.Done()
					case "hang":
						<-release
					case "generator":
						return []string{"Sprinkle party!"}, nil
					}
					return nil, errors.New("offline")
				})
				p := New(ctx, Config{Source: src, Timeout: time.Second, Backoff: 3 * time.Second, Cache: voice.Cache{Dir: t.TempDir()}})
				p.Update(current, PublicState{}, nil)
				synctest.Wait()
				if _, ok := p.Take(1); ok {
					t.Fatal("unexpected audio")
				}
				time.Sleep(2 * time.Second)
				if count.Load() != 1 {
					t.Fatal("backoff", count.Load())
				}
				time.Sleep(2500 * time.Millisecond)
				synctest.Wait()
				if mode == "hang" && count.Load() != 1 || mode != "hang" && count.Load() != 2 {
					t.Fatal("retry", count.Load())
				}
				cancel()
				synctest.Wait()
				before := count.Load()
				time.Sleep(time.Minute)
				if count.Load() != before {
					t.Fatal("retry after cancellation")
				}
			})
		})
	}
}

func TestDisableCancelsPendingSource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		started, stopped := 0, 0
		src := source(func(ctx context.Context, s PublicState) ([]string, error) {
			started++
			<-ctx.Done()
			stopped++
			return nil, ctx.Err()
		})
		p := New(ctx, Config{Source: src})
		p.Update(current, next, nil)
		synctest.Wait()
		p.Update(current, next, nil)
		synctest.Wait()
		if started != 1 || stopped != 0 {
			t.Fatal(started, stopped)
		}
		p.Disable()
		synctest.Wait()
		if started != 1 || stopped != 1 {
			t.Fatal(started, stopped)
		}
	})
}

// Without a working voice no joke can be played, so the model, which Ask Pedro
// shares, must not be asked again and again.
func TestBrokenVoiceStopsAskingTheModel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var asked atomic.Int32
		src := source(func(context.Context, PublicState) ([]string, error) {
			asked.Add(1)
			return []string{"Cue the candy parade!"}, nil
		})
		broken := generator(func(string, string) error { return errors.New("no voice model") })
		p := New(t.Context(), Config{Source: src, Cache: voice.Cache{Dir: t.TempDir(), Generator: broken}})
		p.Update(PublicState{LotNumber: 1, LotName: "Box"}, PublicState{}, nil)
		time.Sleep(time.Minute)
		if asked.Load() != 2 {
			t.Fatalf("asked the model %d times", asked.Load())
		}
	})
}

// A question to Pedro goes first: the joke in flight is dropped and no new one is
// asked for until it is answered. At most one is ever in flight.
func TestHoldFreesTheModel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var asked, open, most atomic.Int32
		src := source(func(ctx context.Context, _ PublicState) ([]string, error) {
			asked.Add(1)
			most.Store(max(most.Load(), open.Add(1)))
			defer open.Add(-1)
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(3 * time.Second):
				return nil, errors.New("no line")
			}
		})
		p := New(t.Context(), Config{Source: src})
		p.Update(PublicState{LotNumber: 1, LotName: "Box"}, PublicState{LotNumber: 2, LotName: "Bag"}, nil)
		time.Sleep(time.Second)
		p.Hold(true)
		synctest.Wait()
		if asked.Load() != 1 || open.Load() != 0 {
			t.Fatal("still in flight", asked.Load(), open.Load())
		}
		time.Sleep(time.Minute)
		if asked.Load() != 1 {
			t.Fatal("asked while held", asked.Load())
		}
		p.Hold(false)
		time.Sleep(time.Minute)
		if asked.Load() < 3 || most.Load() != 1 {
			t.Fatal("after the hold", asked.Load(), most.Load())
		}
	})
}
