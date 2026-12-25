package server

import "sync"

// backlog is how many states a slow page may fall behind before the old ones
// are thrown away. Every message is a full state, so only the newest matters.
const backlog = 32

// broadcaster hands each message to every subscriber without ever waiting for one.
type broadcaster struct {
	mu   sync.Mutex
	subs map[*subscriber]struct{}
}

type subscriber struct {
	messages chan []byte
	after    int
	from     *broadcaster
}

func newBroadcaster() *broadcaster {
	return &broadcaster{subs: map[*subscriber]struct{}{}}
}

func (b *broadcaster) subscribe(first []byte, seq int) *subscriber {
	s := &subscriber{messages: make(chan []byte, backlog), from: b, after: seq}
	s.messages <- frame("", first)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.subs[s] = struct{}{}
	return s
}

func (s *subscriber) close() {
	s.from.mu.Lock()
	defer s.from.mu.Unlock()
	delete(s.from.subs, s)
}

func frame(event string, data []byte) []byte {
	return append(append([]byte(event+"data: "), data...), '\n', '\n')
}

// Voice is transient. Drop it before it can displace a state, and never
// deliver a delayed lookup to a subscriber who joined after that event.
func (b *broadcaster) speak(seq int, data []byte) {
	msg := frame("event: voice\n", data)
	b.mu.Lock()
	defer b.mu.Unlock()
	for s := range b.subs {
		if seq > s.after && len(s.messages) < backlog-1 {
			s.messages <- msg
		}
	}
}

func (b *broadcaster) send(data []byte, stopAt int) {
	msg := frame("", data)
	b.mu.Lock()
	defer b.mu.Unlock()
	for s := range b.subs {
		if stopAt > 0 {
			s.after = stopAt
		}
		select {
		case s.messages <- msg:
			continue
		default:
		}
		s.drain()
		s.messages <- msg // send is the only writer, so there is room now
	}
}

func (s *subscriber) drain() {
	for {
		select {
		case <-s.messages:
		default:
			return
		}
	}
}

// event sends a named message that is not a state. A slow page may miss it.
func (b *broadcaster) event(name string, data []byte) {
	msg := frame("event: "+name+"\n", data)
	b.mu.Lock()
	defer b.mu.Unlock()
	for s := range b.subs {
		if len(s.messages) < backlog-1 {
			s.messages <- msg
		}
	}
}
