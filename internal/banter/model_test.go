package banter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"
)

func TestModel(t *testing.T) {
	s := PublicState{LotNumber: 7, LotName: "Mystery", Clue: "Snap!", Wrapped: true, Phase: "bidding"}
	for _, tc := range []struct{ mode, line string }{
		{"safe", "Cue the candy parade!"}, {"slow", ""}, {"down", ""}, {"garbage", ""},
		{"empty", ""}, {"think", "<think>secret</think>"}, {"analysis", "I should write a cheer."},
		{"multiline", "Reasoning\nSurprise!"}, {"secret", "Peanut surprise!"}, {"player", "Nora!"}, {"call", "Going once!"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Model    string
					Effort   string `json:"reasoning_effort"`
					Max      int    `json:"max_tokens"`
					Messages []struct{ Role, Content string }
				}
				if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Messages) != 2 {
					t.Error("request")
					return
				}
				public, _ := json.Marshal(s)
				if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || body.Model != DefaultModel || body.Effort != "none" || body.Max != 1500 || body.Messages[1].Content != string(public) || body.Messages[0].Content != instructions {
					t.Error(body)
				}
				switch tc.mode {
				case "slow":
					<-r.Context().Done()
					return
				case "down":
					http.Error(w, "offline", 503)
					return
				case "garbage":
					fmt.Fprint(w, "garbage")
					return
				}
				content, _ := json.Marshal(tc.line)
				fmt.Fprintf(w, `{"choices":[{"message":{"content":%s,"reasoning_content":"Never speak this","reasoning":"Never speak this"}}]}`, content)
			}))
			defer srv.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
			defer cancel()
			lines, err := (Model{URL: srv.URL + "/v1/"}).Lines(ctx, s)
			if tc.mode == "slow" && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(err)
			}
			switch tc.mode {
			case "safe":
				if err != nil || len(lines) != 1 || lines[0] != tc.line || Check(lines[0], nil, nil) != nil {
					t.Fatal(lines, err)
				}
			case "secret", "player", "call":
				if err != nil || len(lines) != 1 || Check(lines[0], []string{"peanut"}, []string{"Nora"}) == nil {
					t.Fatal(lines, err)
				}
			default:
				if err == nil || len(lines) > 0 {
					t.Fatal(lines)
				}
			}
		})
	}
}

func TestSlowSpeechCutoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		durations := []int{9, 8, 9, 9}
		calls := 0
		g := speech{generator: generator(func(_, _ string) error {
			time.Sleep(time.Duration(durations[calls]) * time.Second)
			calls++
			return nil
		})}
		for range durations {
			if err := g.Generate("cheer", ""); err != nil {
				t.Fatal(err)
			}
		}
		if err := g.Generate("cheer", ""); err == nil || calls != 4 {
			t.Fatal("expected suspension")
		}
	})
}
