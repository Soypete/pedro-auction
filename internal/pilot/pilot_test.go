package pilot

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// TestMain doubles as the stand-in Pi.
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_PI") == "" {
		os.Exit(m.Run())
	}
	in := bufio.NewScanner(os.Stdin)
	thinking := ""
	for in.Scan() {
		line := in.Text()
		switch {
		case strings.Contains(line, "get_state"):
			fmt.Println(`{"type":"response","command":"get_state","success":true}`)
		case strings.Contains(line, "set_thinking_level"):
			fmt.Println(`{"type":"response","command":"set_thinking_level","success":true}`)
			thinking = line
		case strings.Contains(line, "stream"):
			fmt.Println(`{"type":"message_update","assistantMessageEvent":{"type":"thinking_delta","delta":"hm"}}`)
			fmt.Println(`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"Hello "}}`)
			fmt.Println(`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"all!"}}`)
		case strings.Contains(line, "abort"):
			fmt.Println(`{"type":"response","command":"abort","success":true}`)
			fmt.Println(`{"type":"message_end","message":{"role":"assistant","stopReason":"aborted","content":[]}}`)
			fmt.Println(`{"type":"agent_settled"}`)
		case strings.Contains(line, "how hard"):
			fmt.Printf(`{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":%q}]}}`+"\n", thinking)
			fmt.Println(`{"type":"agent_settled"}`)
		case strings.Contains(line, "hang"):
			time.Sleep(time.Hour)
		case strings.Contains(line, "die"):
			os.Exit(1)
		case strings.Contains(line, "model down"):
			fmt.Println(`{"type":"message_end","message":{"role":"assistant","stopReason":"error","content":[]}}`)
		default:
			fmt.Println(`{"type":"response","command":"prompt","success":true}`)
			fmt.Println(`{"type":"message_end","message":{"role":"user","content":"text"}}`)
			fmt.Println(`{"type":"tool_execution_start","toolCallId":"1","toolName":"bid","args":{"amount":45}}`)
			fmt.Println(`{"type":"tool_execution_end","toolCallId":"1","toolName":"bid","isError":true,"result":{"content":[{"type":"text","text":"Ben has $40"}]}}`)
			fmt.Printf(`{"type":"message_end","message":{"role":"assistant","content":[{"type":"thinking"},{"type":"text","text":"%s"}]}}`+"\n", os.Getenv("TOKEN"))
			fmt.Println(`{"type":"agent_settled"}`)
		}
	}
}

func startFake(t *testing.T, called func(Call)) *Pilot {
	t.Helper()
	p := New(t.Context(), Config{Command: []string{os.Args[0]}, Env: []string{"FAKE_PI=1"}, TokenEnv: "TOKEN",
		Timeout: 300 * time.Millisecond, Restart: 10 * time.Millisecond, Called: called})
	waitReady(t, p)
	return p
}

func waitReady(t *testing.T, p *Pilot) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !p.Ready(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("pi did not start")
		}
	}
}

func TestAskReturnsAnswerAndReportsCalls(t *testing.T) {
	calls := make(chan Call, 1)
	p := startFake(t, func(c Call) { calls <- c })
	token, err := p.Ask(t.Context(), Prompt{Text: "hello"})
	if err != nil || !p.Owns(token) || p.Owns("") || p.Owns("x") {
		t.Fatalf("answer %q, %v", token, err)
	}
	c := <-calls
	if c.Tool != "bid" || string(c.Args) != `{"amount":45}` || c.Result != "Ben has $40" || !c.Failed {
		t.Fatalf("%+v", c)
	}
}

func TestPiIsReplacedAfterTrouble(t *testing.T) {
	p := startFake(t, nil)
	for _, c := range []struct {
		say  string
		want error
	}{{"hang", ErrSlow}, {"die", ErrDown}, {"model down", nil}} {
		waitReady(t, p)
		old := p.current().token
		began := time.Now()
		if _, err := p.Ask(t.Context(), Prompt{Text: c.say}); err == nil || (c.want != nil && !errors.Is(err, c.want)) {
			t.Fatalf("%s: %v", c.say, err)
		}
		if p.Owns(old) {
			t.Fatalf("%s: the old process may still act", c.say)
		}
		if took := time.Since(began); took > 2*time.Second {
			t.Fatalf("%s took %v", c.say, took)
		}
		waitReady(t, p)
		if _, err := p.Ask(t.Context(), Prompt{Text: "hello"}); err != nil {
			t.Fatalf("after %s: %v", c.say, err)
		}
	}
}

func TestMissingPiIsOnlyAnError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		p := New(ctx, Config{Command: []string{"/no/such/pi"}, Timeout: time.Second, Restart: time.Minute})
		synctest.Wait()
		if _, err := p.Ask(ctx, Prompt{Text: "hello"}); !errors.Is(err, ErrDown) || p.Ready() {
			t.Fatal(err)
		}
		cancel()
	})
}

func TestStoppedRequestLeavesPiReady(t *testing.T) {
	p := startFake(t, nil)
	pi := p.current().token
	ctx, stop := context.WithCancel(t.Context())
	var said strings.Builder
	_, err := p.Ask(ctx, Prompt{Text: "stream", Said: func(piece string) {
		if said.WriteString(piece); piece == "all!" {
			stop()
		}
	}})
	if !errors.Is(err, ErrStopped) || said.String() != "Hello all!" {
		t.Fatalf("%v after %q", err, said.String())
	}
	if token, err := p.Ask(t.Context(), Prompt{Text: "hello"}); err != nil || token != pi {
		t.Fatalf("after a stop: %v, want the same process", err)
	}
	if _, err := p.Ask(ctx, Prompt{Text: "hello"}); !errors.Is(err, ErrStopped) {
		t.Fatalf("a request stopped before its turn: %v", err)
	}
	ctx, stop = context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer stop()
	if _, err := p.Ask(ctx, Prompt{Text: "hang"}); err == nil || p.Owns(pi) {
		t.Fatalf("a Pi that does not stop must be replaced: %v", err)
	}
}

func TestThinkingLevel(t *testing.T) {
	p := startFake(t, nil)
	for _, level := range []string{"off", "low", ""} {
		got, err := p.Ask(t.Context(), Prompt{Text: "how hard", Thinking: level})
		want := level
		if level == "" {
			want = "low" // the last one
		}
		if err != nil || !strings.Contains(got, want) {
			t.Fatalf("%q: %q, %v", level, got, err)
		}
	}
}
