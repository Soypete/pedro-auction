// Package pilot keeps one Pi process running and puts one request at a time to
// it. Nothing in the auction waits for it: a slow, dead or missing Pi only means
// that Ask returns an error.
package pilot

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

var (
	ErrDown = errors.New("pi is not running")
	ErrSlow = errors.New("pi took too long")
	// ErrStopped means that the caller's context ended first. Pi dropped the
	// request and is ready for the next one.
	ErrStopped = errors.New("the request was stopped")
)

// abortWait is how long Pi gets to drop a request before it is replaced.
const abortWait = time.Second

// Prompt is one request. Thinking is one of Pi's levels; empty keeps the last
// one. Said gets the answer piece by piece while the model writes it, with a
// line break after each message.
type Prompt struct {
	Text     string
	Thinking string
	Said     func(string)
}

// Call is one finished tool call.
type Call struct {
	At     time.Time
	Tool   string
	Args   json.RawMessage
	Result string
	Failed bool
	Took   time.Duration
}

// Config says how to run Pi. Command must speak Pi's RPC protocol. TokenEnv is
// the variable that carries the running process's token.
type Config struct {
	Command  []string
	Env      []string
	TokenEnv string
	Timeout  time.Duration
	Restart  time.Duration
	Called   func(Call) // told about every tool call, from one goroutine
}

type Pilot struct {
	cfg Config
	ask sync.Mutex // held for one request

	mu   sync.Mutex
	proc *process
}

// New starts Pi and keeps restarting it until ctx ends.
func New(ctx context.Context, cfg Config) *Pilot {
	p := &Pilot{cfg: cfg}
	go p.keep(ctx)
	return p
}

// Ready says whether Pi has started and can take a request.
func (p *Pilot) Ready() bool { return p.current() != nil }

// Owns says whether token belongs to the process running now. A process that was
// stopped, for being slow say, loses its right to act at once.
func (p *Pilot) Owns(token string) bool {
	proc := p.current()
	return proc != nil && token != "" && token == proc.token
}

func (p *Pilot) current() *process {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.proc
}

func (p *Pilot) set(proc *process) {
	p.mu.Lock()
	p.proc = proc
	p.mu.Unlock()
}

// Ask puts one request to Pi and returns its last words. When it returns, nothing
// of the request can still happen: Pi has finished it or dropped it, or the
// process is replaced.
func (p *Pilot) Ask(ctx context.Context, prompt Prompt) (string, error) {
	p.ask.Lock()
	defer p.ask.Unlock()
	if ctx.Err() != nil {
		return "", ErrStopped
	}
	proc := p.current()
	if proc == nil {
		return "", ErrDown
	}
	answer, err := proc.prompt(ctx, prompt, p.cfg.Timeout)
	if err != nil && !errors.Is(err, ErrStopped) {
		p.set(nil)
		proc.stop()
	}
	return answer, err
}

func (p *Pilot) keep(ctx context.Context) {
	reported := false
	for ctx.Err() == nil {
		proc, err := p.start(ctx)
		if err == nil {
			p.set(proc)
			reported = false
			<-proc.done
			p.mu.Lock()
			if p.proc == proc {
				p.proc = nil
			}
			p.mu.Unlock()
		} else if !reported && ctx.Err() == nil {
			log.Printf("Pedro is not available: %v", err)
			reported = true
		}
		select {
		case <-ctx.Done():
		case <-time.After(p.cfg.Restart):
		}
	}
}

type process struct {
	token    string
	thinking string // the level it was last told
	stdin    io.WriteCloser
	events   chan event
	done     chan struct{}
	stop     context.CancelFunc
}

type event struct {
	Type       string
	Command    string
	Success    bool
	ToolCallID string
	ToolName   string
	Args       json.RawMessage
	IsError    bool
	Result     struct{ Content []content }
	Message    struct {
		Role       string
		StopReason string
		Content    json.RawMessage
	}
	AssistantMessageEvent struct{ Type, Delta string }
}

type content struct{ Type, Text string }

func words(parts []content) string {
	var b strings.Builder
	for _, c := range parts {
		if c.Type == "text" {
			b.WriteString(c.Text)
		}
	}
	return strings.TrimSpace(b.String())
}

// start runs Pi and waits until it answers.
func (p *Pilot) start(parent context.Context) (*process, error) {
	ctx, cancel := context.WithCancel(parent)
	proc := &process{token: rand.Text(), events: make(chan event, 64), done: make(chan struct{}), stop: cancel}
	cmd := exec.CommandContext(ctx, p.cfg.Command[0], p.cfg.Command[1:]...)
	cmd.Env = append(append(os.Environ(), p.cfg.Env...), p.cfg.TokenEnv+"="+proc.token)
	cmd.WaitDelay = time.Second
	var complaint tail
	cmd.Stderr = &complaint
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	proc.stdin = stdin
	go func() {
		p.read(ctx, stdout, proc.events)
		cancel()
		cmd.Wait()
		close(proc.done)
	}()
	if err := proc.send(map[string]string{"type": "get_state"}); err == nil {
		for wait := time.After(15 * time.Second); ; {
			select {
			case ev := <-proc.events:
				if ev.Type == "response" && ev.Success {
					return proc, nil
				}
				continue
			case <-proc.done:
			case <-wait:
			}
			break
		}
	}
	cancel()
	<-proc.done
	return nil, errors.New("it did not start: " + complaint.String())
}

// read passes on the events a request needs and reports finished tool calls.
func (p *Pilot) read(ctx context.Context, stdout io.Reader, out chan<- event) {
	in := bufio.NewReader(stdout)
	type begun struct {
		at   time.Time
		args json.RawMessage
	}
	calls := map[string]begun{}
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			return
		}
		var ev event
		if json.Unmarshal(line, &ev) != nil {
			continue
		}
		switch ev.Type {
		case "tool_execution_start":
			calls[ev.ToolCallID] = begun{time.Now(), ev.Args}
		case "tool_execution_end":
			if c, ok := calls[ev.ToolCallID]; ok && p.cfg.Called != nil {
				delete(calls, ev.ToolCallID)
				p.cfg.Called(Call{c.at, ev.ToolName, c.args, words(ev.Result.Content), ev.IsError, time.Since(c.at)})
			}
		case "message_update":
			if ev.AssistantMessageEvent.Type != "text_delta" {
				continue
			}
			fallthrough
		case "response", "message_end", "agent_settled":
			select {
			case out <- ev:
			case <-ctx.Done():
				return
			}
		}
	}
}

func (proc *process) send(command map[string]string) error {
	line, err := json.Marshal(command)
	if err != nil {
		return err
	}
	_, err = proc.stdin.Write(append(line, '\n'))
	return err
}

func (proc *process) prompt(ctx context.Context, p Prompt, timeout time.Duration) (string, error) {
	if p.Thinking != "" && p.Thinking != proc.thinking {
		if proc.send(map[string]string{"type": "set_thinking_level", "level": p.Thinking}) != nil {
			return "", ErrDown
		}
		proc.thinking = p.Thinking
	}
	if proc.send(map[string]string{"type": "prompt", "message": p.Text}) != nil {
		return "", ErrDown
	}
	said := p.Said
	if said == nil {
		said = func(string) {}
	}
	answer, stopped, slow := "", ctx.Done(), time.After(timeout)
	for {
		select {
		case <-stopped:
			if proc.send(map[string]string{"type": "abort"}) != nil {
				return "", ErrDown
			}
			stopped, slow, said = nil, time.After(abortWait), func(string) {}
		case <-slow:
			return "", ErrSlow
		case <-proc.done:
			return "", ErrDown
		case ev := <-proc.events:
			switch {
			case ev.Type == "message_update":
				said(ev.AssistantMessageEvent.Delta)
			case ev.Type == "agent_settled" && stopped == nil && ctx.Err() != nil:
				return "", ErrStopped
			case ev.Type == "agent_settled":
				return answer, nil
			case stopped == nil && ctx.Err() != nil: // only the end matters now
			case ev.Type == "response" && !ev.Success:
				return "", errors.New("pi refused the request")
			case ev.Type == "message_end" && ev.Message.Role == "assistant":
				if ev.Message.StopReason == "error" {
					return "", errors.New("the model did not answer")
				}
				said("\n")
				var parts []content
				json.Unmarshal(ev.Message.Content, &parts)
				if text := words(parts); text != "" {
					answer = text
				}
			}
		}
	}
}

// tail keeps the end of what Pi writes to stderr.
type tail struct {
	mu   sync.Mutex
	text []byte
}

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.text = append(t.text, b...)
	t.text = t.text[max(0, len(t.text)-300):]
	return len(b), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.text))
}
