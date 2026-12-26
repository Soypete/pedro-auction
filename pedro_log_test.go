package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/auctiontest"
	"github.com/Soypete/pedro-auction/internal/pilot"
	"github.com/Soypete/pedro-auction/internal/server"
)

type noLog struct{}

func (noLog) Append(...auction.Event) error { return nil }

// pi.log says which tool ran and how it ended, and repeats nothing that was said.
func TestPiLogKeepsNoWords(t *testing.T) {
	prizes := []auction.Prize{}
	for i := range 29 {
		prizes = append(prizes, auction.Prize{Lot: i + 1, Name: "Item"})
	}
	a, err := server.New(noLog{}, nil, server.Setup{Players: auctiontest.Guests(t), Prizes: prizes}, func() int64 { return 1 })
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		call pilot.Call
		want string
	}{
		{pilot.Call{Tool: "bid", Args: json.RawMessage(`{"player":"my secret","amount":45}`), Result: `Refused. There is no player "my secret"`}, "refused"},
		{pilot.Call{Tool: "my secret", Result: "my secret", Failed: true}, "failed"},
		{pilot.Call{Tool: "sold", Result: "Not done yet. The phone shows my secret"}, "needs tap"},
		{pilot.Call{Tool: "mute", Result: "my secret"}, "ok"},
	} {
		b, err := json.Marshal(logged(a, c.call))
		if err != nil || strings.Contains(string(b), "secret") || !strings.Contains(string(b), `"result":"`+c.want+`"`) {
			t.Errorf("%v: %s", c.call.Tool, b)
		}
	}
}
