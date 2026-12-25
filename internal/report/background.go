package report

import (
	"log"
	"os"
	"sync"

	"github.com/Soypete/pedro-auction/internal/auction"
)

type EventLog interface{ Append(...auction.Event) error }

// Recorder forwards commits to the durable log. Only the worker touches CSV
// files. Events are immutable, so a slice prefix is a complete snapshot.
type Recorder struct {
	mu      sync.Mutex
	log     EventLog
	events  []auction.Event
	pending chan []auction.Event
	done    chan struct{}
}

func New(path string, durable EventLog, history []auction.Event) *Recorder {
	return start(durable, history, func(events []auction.Event) error { return Write(path, events) }, func(err error) { log.Printf("CSV report: %v", err) })
}

func start(durable EventLog, history []auction.Event, write func([]auction.Event) error, warn func(error)) *Recorder {
	r := &Recorder{log: durable, events: history, pending: make(chan []auction.Event, 1), done: make(chan struct{})}
	if len(history) > 0 {
		r.pending <- history
	}
	go func() {
		defer close(r.done)
		failed := false
		for snapshot := range r.pending {
			err := write(snapshot)
			if err != nil && !failed {
				warn(err)
			}
			failed = err != nil
		}
	}()
	return r
}

func (r *Recorder) Append(events ...auction.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.log == nil {
		return os.ErrClosed
	}
	if err := r.log.Append(events...); err != nil {
		return err
	}
	r.events = append(r.events, events...)
	// Only this producer can fill the single slot. Replace a queued snapshot
	// without ever waiting for the worker to finish a write.
	select {
	case <-r.pending:
	default:
	}
	r.pending <- r.events
	return nil
}

// Close drains the latest snapshot before the underlying log is unlocked.
func (r *Recorder) Close() {
	r.mu.Lock()
	if r.log != nil {
		r.log = nil
		close(r.pending)
	}
	r.mu.Unlock()
	<-r.done
}
