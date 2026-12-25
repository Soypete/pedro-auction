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
	for in.Scan() {
		line := in.Text()
		switch {
		case strings.Contains(line, "get_state"):
			fmt.Println(`{"type":"response","command":"get_state","success":true}`)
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
	token, err := p.Ask(t.Context(), "hello")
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
		if _, err := p.Ask(t.Context(), c.say); err == nil || (c.want != nil && !errors.Is(err, c.want)) {
			t.Fatalf("%s: %v", c.say, err)
		}
		if p.Owns(old) {
			t.Fatalf("%s: the old process may still act", c.say)
		}
		if took := time.Since(began); took > 2*time.Second {
			t.Fatalf("%s took %v", c.say, took)
		}
		waitReady(t, p)
		if _, err := p.Ask(t.Context(), "hello"); err != nil {
			t.Fatalf("after %s: %v", c.say, err)
		}
	}
}

func TestMissingPiIsOnlyAnError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		p := New(ctx, Config{Command: []string{"/no/such/pi"}, Timeout: time.Second, Restart: time.Minute})
		synctest.Wait()
		if _, err := p.Ask(ctx, "hello"); !errors.Is(err, ErrDown) || p.Ready() {
			t.Fatal(err)
		}
		cancel()
	})
}
