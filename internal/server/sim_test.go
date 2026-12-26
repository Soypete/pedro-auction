package server_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/auctiontest"
	"github.com/Soypete/pedro-auction/internal/banter"
	"github.com/Soypete/pedro-auction/internal/eventlog"
	"github.com/Soypete/pedro-auction/internal/server"
)

// The state types are written from the contract, not taken from the auction
// package, so a renamed or missing field shows up here.
type roomState struct {
	Steal       *struct{ Number, Total int } `json:"steal"`
	Phase       string                       `json:"phase"`
	Paused      bool                         `json:"paused"`
	Muted       bool                         `json:"muted"`
	NowMS       int64                        `json:"now_ms"`
	DeadlineMS  int64                        `json:"deadline_ms"`
	RemainingMS int64                        `json:"remaining_ms"`
	Completed   int                          `json:"completed"`
	TotalLots   int                          `json:"total_lots"`
	Lot         *struct {
		Number  int    `json:"number"`
		Name    string `json:"name"`
		Wrapped bool   `json:"wrapped"`
		Clue    string `json:"clue"`
	} `json:"lot"`
	HighBid    int    `json:"high_bid"`
	HighBidder string `json:"high_bidder"`
	Pot        int    `json:"pot"`
	Payout     *struct {
		PerPerson int `json:"per_person"`
		Total     int `json:"total"`
		Carry     int `json:"carry"`
	} `json:"payout"`
	Winners []struct {
		StolenFrom string `json:"stolen_from"`
		StolenFor  int    `json:"stolen_for"`
		Lot        int    `json:"lot"`
		Name       string `json:"name"`
		Player     string `json:"player"`
		Price      int    `json:"price"`
		Gift       bool   `json:"gift"`
		Contents   string `json:"contents"`
	} `json:"winners"`
}

type hostState struct {
	StealNext bool `json:"steal_next"`
	Stealable []struct {
		Lot          int
		Name, Player string
	} `json:"stealable"`
	roomState
	Players []struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Balance int    `json:"balance"`
		Prizes  int    `json:"prizes"` // host.js prints it as a number
	} `json:"players"`
	Bank      int      `json:"bank"`
	MinBid    int      `json:"min_bid"`
	Shortfall int      `json:"shortfall"`
	NoPrize   []string `json:"no_prize"`
	CanUndo   bool     `json:"can_undo"`
	Upcoming  []int    `json:"upcoming"`
}

func (h hostState) balance(id string) int {
	for _, p := range h.Players {
		if p.ID == id {
			return p.Balance
		}
	}
	return -1
}

func secret(lot int) string { return fmt.Sprintf("SECRET-%02d-CONTENTS", lot) }

func prizes(t *testing.T) []auction.Prize {
	t.Helper()
	var csv strings.Builder
	csv.WriteString("lot,name,wrapped,secret_contents,clue\n")
	for lot := 1; lot <= 29; lot++ {
		fmt.Fprintf(&csv, "%d,Prize %d,%t,%s,Clue %d\n", lot, lot, lot%2 == 0, secret(lot), lot)
	}
	ps, err := auction.LoadPrizes(strings.NewReader(csv.String()))
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

// countingLog counts the events saved, so a test knows how many messages to
// expect, and can be told to fail like a full disk.
type countingLog struct {
	*eventlog.Log[auction.Event]
	saved int
	full  bool
}

func (l *countingLog) Append(evs ...auction.Event) error {
	if l.full {
		return errors.New("disk full")
	}
	if err := l.Log.Append(evs...); err != nil {
		return err
	}
	l.saved += len(evs)
	return nil
}

// party is one running server with a fake clock, driven only over HTTP, and with
// both pages connected. It checks every message the pages get.
type party struct {
	steals             []int
	voiceDir, endpoint string
	t                  *testing.T
	path               string
	clock              atomic.Int64
	log                *countingLog
	auction            *server.Auction
	web                *httptest.Server
	host, room         *bufio.Reader
	streams            []io.Closer
	seen               int // events already checked
	state              hostState
	checked            int // messages checked over the whole test
}

func newParty(t *testing.T) *party {
	return partyWithVoice(t, "", "")
}

func partyWithVoice(t *testing.T, dir, endpoint string, steals ...int) *party {
	t.Parallel()
	p := &party{t: t, steals: steals, voiceDir: dir, endpoint: endpoint, path: filepath.Join(t.TempDir(), "auction.jsonl")}
	p.clock.Store(1_800_000_000_000)
	p.open()
	t.Cleanup(p.close)
	return p
}

func (p *party) open() {
	p.t.Helper()
	l, history, err := eventlog.Open[auction.Event](p.path)
	if err != nil {
		p.t.Fatal(err)
	}
	var setup server.Setup
	if len(history) == 0 {
		setup = server.Setup{Players: auctiontest.Guests(p.t), Prizes: prizes(p.t), Steals: p.steals}
	}
	p.log = &countingLog{Log: l}
	p.auction, err = server.New(p.log, history, setup, p.clock.Load)
	if err != nil {
		p.t.Fatal(err)
	}
	p.auction.EnableVoice(p.t.Context(), p.voiceDir)
	p.auction.EnableBanter(p.t.Context(), banter.Model{URL: p.endpoint})
	pages := fstest.MapFS{"host.html": {Data: []byte("HOST")}, "room.html": {Data: []byte("ROOM")}, "a.js": {Data: []byte("JS")}}
	p.web = httptest.NewServer(server.Handler(p.auction, pages, server.Access{}))
	p.host, p.room = p.connect("/api/host/events"), p.connect("/api/room/events")
	p.seen = p.log.saved
	p.checkNext()
}

func (p *party) close() {
	for _, s := range p.streams {
		s.Close()
	}
	p.streams = nil
	p.web.Close()
	p.log.Close()
}

// restart stops the server without any goodbye and starts it from the log,
// away milliseconds later.
func (p *party) restart(away int64) {
	p.t.Helper()
	p.close()
	p.clock.Add(away)
	p.open()
}

func (p *party) connect(path string) *bufio.Reader {
	p.t.Helper()
	resp, err := http.Get(p.web.URL + path)
	if err != nil {
		p.t.Fatal(err)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		p.t.Fatalf("%s: content type %q", path, ct)
	}
	p.streams = append(p.streams, resp.Body)
	return bufio.NewReader(resp.Body)
}

func readMessage(t *testing.T, r *bufio.Reader) []byte {
	t.Helper()
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		if string(line) == "event: voice\n" {
			data, err := r.ReadBytes('\n')
			if err != nil || !bytes.Contains(data, []byte(`"urls":[]`)) {
				t.Fatalf("unexpected audio in silent simulation %s %v", data, err)
			}
			continue
		}
		if data, ok := bytes.CutPrefix(line, []byte("data: ")); ok {
			return data
		}
	}
}

// checkNext reads one message from each stream and checks what must always hold.
func (p *party) checkNext() {
	p.t.Helper()
	p.checked++
	p.state = hostState{}
	if err := json.Unmarshal(readMessage(p.t, p.host), &p.state); err != nil {
		p.t.Fatal(err)
	}
	total := p.state.Pot + p.state.Bank
	for _, pl := range p.state.Players {
		if pl.Balance < 0 {
			p.t.Fatalf("%s has %d", pl.ID, pl.Balance)
		}
		total += pl.Balance
	}
	if total != 3600 || len(p.state.Players) != 29 {
		p.t.Fatalf("money adds up to %d over %d players", total, len(p.state.Players))
	}

	raw := readMessage(p.t, p.room)
	var room roomState
	if err := json.Unmarshal(raw, &room); err != nil {
		p.t.Fatal(err)
	}
	done := map[int]bool{}
	for _, w := range room.Winners {
		done[w.Lot] = true
		if w.Contents != secret(w.Lot) {
			p.t.Fatalf("winner of lot %d has contents %q", w.Lot, w.Contents)
		}
	}
	for lot := 1; lot <= 29; lot++ {
		if !done[lot] && bytes.Contains(raw, []byte(secret(lot))) {
			p.t.Fatalf("room message holds the contents of unsold lot %d: %s", lot, raw)
		}
	}
	for _, private := range []string{`"steal_next"`, `"stealable"`, `"balance"`, `"no_prize"`, `"bank"`, `"players"`, `"shortfall"`, `"min_bid"`} {
		if bytes.Contains(raw, []byte(private)) {
			p.t.Fatalf("room message holds %s: %s", private, raw)
		}
	}
	if (room.Steal == nil) != (p.state.Steal == nil) || room.Steal != nil && (*room.Steal != *p.state.Steal || room.Lot != nil) {
		p.t.Fatalf("room disagrees about steal: %s", raw)
	}
	if len(done) != room.Completed || room.Phase != p.state.Phase || room.Pot != p.state.Pot {
		p.t.Fatalf("room and host disagree: %s", raw)
	}
}

// catchUp checks the message for every event saved since the last call.
func (p *party) catchUp() {
	p.t.Helper()
	for ; p.seen < p.log.saved; p.seen++ {
		p.checkNext()
	}
}

type action map[string]any

// postAction sends a host action as the host page does.
func postAction(url string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequest("POST", url+"/api/host/action", body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", url)
	return http.DefaultClient.Do(req)
}

func (p *party) post(body action) (int, string) {
	p.t.Helper()
	data, _ := json.Marshal(body)
	resp, err := postAction(p.web.URL, bytes.NewReader(data))
	if err != nil {
		p.t.Fatal(err)
	}
	defer resp.Body.Close()
	var got struct {
		OK      bool   `json:"ok"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		p.t.Fatal(err)
	}
	if got.OK != (resp.StatusCode == 200) || got.OK == (got.Message != "") {
		p.t.Fatalf("%v: status %d with %+v", body, resp.StatusCode, got)
	}
	p.catchUp()
	return resp.StatusCode, got.Code
}

func (p *party) do(body action) {
	p.t.Helper()
	if status, code := p.post(body); status != 200 {
		p.t.Fatalf("%v: %d %s in %+v", body, status, code, p.state.roomState)
	}
}

func (p *party) refused(want string, body action) {
	p.t.Helper()
	before := p.log.saved
	if status, code := p.post(body); status != 409 || code != want {
		p.t.Fatalf("%v: got %d %q, want 409 %q", body, status, code, want)
	}
	if p.log.saved != before {
		p.t.Fatalf("%v: refused but saved an event", body)
	}
}

func (p *party) act(name string)            { p.t.Helper(); p.do(action{"action": name}) }
func (p *party) bid(player string, amt int) { p.t.Helper(); p.do(bid(player, amt)) }

func bid(player string, amt int) action {
	return action{"action": "bid", "player": player, "amount": amt}
}

// wait moves the fake clock in real-sized ticks, as Run would.
func (p *party) wait(d time.Duration) {
	p.t.Helper()
	const step = 100
	for left := d.Milliseconds(); left > 0; left -= step {
		p.clock.Add(min(step, left))
		if err := p.auction.Tick(); err != nil {
			p.t.Fatal(err)
		}
		p.catchUp()
	}
}

func (p *party) want(what string, got, want any) {
	p.t.Helper()
	if got != want {
		p.t.Fatalf("%s is %v, want %v (state %+v)", what, got, want, p.state.roomState)
	}
}

func (p *party) phase(want string) { p.t.Helper(); p.want("phase", p.state.Phase, want) }

// sell runs a plain lot: start, one bid, host taps sold, and any payout due.
func (p *party) sell(player string, amt int) {
	p.t.Helper()
	p.act("start")
	p.bid(player, amt)
	p.act("sold")
	p.payoutIfDue()
}

func (p *party) payoutIfDue() {
	p.t.Helper()
	if p.state.Phase != "payout" {
		return
	}
	if p.state.Completed%5 != 0 {
		p.t.Fatalf("payout after %d lots", p.state.Completed)
	}
	pot, due := p.state.Pot, p.state.Payout
	if due == nil || due.PerPerson != pot/290*10 || due.Total != due.PerPerson*29 || due.Carry != pot-due.Total {
		p.t.Fatalf("payout %+v with $%d in the pot", due, pot)
	}
	nora := p.state.balance("nora")
	p.refused("wrong_phase", action{"action": "start"})
	p.act("payout")
	p.act("undo")
	p.phase("payout")
	p.want("pot", p.state.Pot, pot)
	p.want("nora's balance", p.state.balance("nora"), nora)
	p.act("payout")
	p.phase("making_change")
	p.want("pot", p.state.Pot, due.Carry)
	p.want("nora's balance", p.state.balance("nora"), nora+due.PerPerson)
	if p.state.Payout == nil || *p.state.Payout != *due {
		p.t.Fatalf("payout while making change is %+v, want %+v", p.state.Payout, due)
	}
	p.refused("wrong_phase", action{"action": "start"})
	p.act("continue")
	p.phase("ready")
}

func TestFullAuction(t *testing.T) {
	t.Run("unreachable", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		srv.Close()
		fullAuction(t, t.TempDir(), srv.URL)
	})
	t.Run("missing", func(t *testing.T) { fullAuction(t, filepath.Join(t.TempDir(), "missing"), "") })
	t.Run("empty", func(t *testing.T) { fullAuction(t, t.TempDir(), "") })
}
func fullAuction(t *testing.T, dir, endpoint string) {
	p := partyWithVoice(t, dir, endpoint)
	p.phase("ready")
	p.want("can_undo", p.state.CanUndo, false)
	p.refused("nothing_to_undo", action{"action": "undo"})
	p.refused("wrong_phase", bid("nora", 5))

	// Lot 1: a tie, the bid rules, and the clock running out.
	p.act("start")
	p.want("lot", p.state.Lot.Number, 1)
	p.want("remaining", p.state.RemainingMS, int64(30000))
	p.want("min bid", p.state.MinBid, 20)
	p.refused("bid_too_low", bid("nora", 0))
	p.refused("bid_too_low", bid("nora", 15))
	p.refused("bad_step", bid("nora", 22))
	p.refused("unknown_player", bid("santa", 10))
	p.bid("nora", 20)
	p.want("min bid", p.state.MinBid, 25)
	p.want("remaining", p.state.RemainingMS, int64(30000))
	p.refused("bid_too_low", bid("gus", 20)) // the tie: first tapped stands
	p.want("high bidder", p.state.HighBidder, "nora")
	p.wait(21 * time.Second)
	p.bid("gus", 25)
	p.want("remaining", p.state.RemainingMS, int64(10000))
	p.wait(10 * time.Second)
	p.phase("going_once")
	p.wait(2 * time.Second)
	p.phase("going_twice")
	p.bid("nora", 30)
	p.phase("bidding")
	p.want("remaining", p.state.RemainingMS, int64(10000))
	p.wait(14 * time.Second)
	p.phase("ready")
	p.want("winner", p.state.Winners[0].Player, "nora")
	p.want("nora's balance", p.state.balance("nora"), 70)

	// Undo the automatic sale: the lot is live again, paused, with nora's bid.
	p.act("undo")
	p.want("completed", p.state.Completed, 0)
	p.want("lot", p.state.Lot.Number, 1)
	p.want("paused", p.state.Paused, true)
	p.want("high bid", p.state.HighBid, 30)
	p.want("nora's balance", p.state.balance("nora"), 100)
	// Undo the bid too: gus leads again.
	p.act("undo")
	p.want("paused", p.state.Paused, true)
	p.want("high bidder", p.state.HighBidder, "gus")
	p.want("high bid", p.state.HighBid, 25)
	p.wait(time.Minute) // paused: nothing runs out
	p.want("completed", p.state.Completed, 0)
	p.act("resume")
	p.act("sold")
	p.want("winner", p.state.Winners[0].Player, "gus")

	// Lot 2: nobody bids, so it goes to the end.
	p.act("start")
	p.want("lot", p.state.Lot.Number, 2)
	p.wait(30 * time.Second)
	p.phase("ready")
	p.want("last upcoming lot", p.state.Upcoming[len(p.state.Upcoming)-1], 2)

	// Lot 3: a pooled-cash override.
	p.act("start")
	p.refused("over_balance", bid("ivy", 150))
	over := bid("ivy", 150)
	over["override"] = true
	p.do(over)
	p.act("sold")
	p.phase("settling")
	p.want("shortfall", p.state.Shortfall, 50)
	p.refused("not_enough_cash", action{"action": "settle"})
	p.refused("not_enough_cash", action{"action": "transfer", "from": "ben", "player": "ivy", "amount": 105})
	p.do(action{"action": "transfer", "from": "ben", "player": "ivy", "amount": 30})
	p.want("shortfall", p.state.Shortfall, 20)
	p.do(action{"action": "transfer", "from": "beatrix", "player": "ivy", "amount": 20})
	p.act("undo")
	p.want("shortfall", p.state.Shortfall, 20)
	p.do(action{"action": "transfer", "from": "stella", "player": "ivy", "amount": 20})
	p.act("settle")
	p.phase("ready")
	p.want("ivy's balance", p.state.balance("ivy"), 0)
	p.want("beatrix's balance", p.state.balance("beatrix"), 100)

	// Lot 4: killed mid-lot and restarted ten minutes later.
	p.act("start")
	p.want("lot", p.state.Lot.Number, 4)
	p.wait(5 * time.Second)
	p.bid("silas", 25)
	p.wait(3 * time.Second)
	p.restart(10 * 60 * 1000)
	p.phase("bidding")
	p.want("paused", p.state.Paused, true)
	p.want("lot", p.state.Lot.Number, 4)
	p.want("high bidder", p.state.HighBidder, "silas")
	p.want("remaining", p.state.RemainingMS, int64(25000)) // as of the last event
	p.wait(time.Minute)
	p.phase("bidding")
	p.act("resume")
	p.want("remaining", p.state.RemainingMS, int64(25000))
	p.wait(29 * time.Second)
	p.want("winner", p.state.Winners[2].Player, "silas")

	// Killed while going twice: at least 10 seconds come back.
	p.act("start")
	p.bid("ingrid", 20)
	p.wait(33 * time.Second)
	p.phase("going_twice")
	p.restart(1000)
	p.want("paused", p.state.Paused, true)
	p.want("remaining", p.state.RemainingMS, int64(10000))
	p.act("resume")
	p.bid("desmond", 25)
	p.act("sold")

	// Lot 6 is skipped, which is not a no-bid round. The high bid is dropped.
	p.act("start")
	p.bid("matilda", 50)
	p.act("skip")
	p.phase("ready")
	p.want("last upcoming lot", p.state.Upcoming[len(p.state.Upcoming)-1], 6)

	// Lot 7 completes five: the pot is 25+150+25+25+20, under $290.
	p.sell("matilda", 20)
	p.want("completed", p.state.Completed, 5)
	p.want("pot", p.state.Pot, 245)

	p.act("mute")
	p.want("muted", p.state.Muted, true)
	p.act("unmute")

	// Sell on until only the unsold lot 2 and the skipped lot 6 are left.
	buyers := []string{"winnie", "otto", "felix", "quentin", "daphne", "jasper", "marcus", "oscar", "tessa", "zelda",
		"bruno", "rosalind", "clara", "juno", "victor", "ophelia", "astrid", "ingrid", "beatrix", "stella", "leopold", "winnie"}
	for i, who := range buyers {
		p.sell(who, 40+5*(i%3))
	}
	p.want("completed", p.state.Completed, 27)

	// Lot 2 again: a second round without bids, so it is a gift.
	p.act("start")
	p.want("lot", p.state.Lot.Number, 2)
	p.wait(30 * time.Second)
	p.phase("gift")
	p.refused("wrong_phase", action{"action": "start"})
	status, _ := p.post(action{"action": "gift", "player": "winnie"}) // already has two
	p.want("status of a gift to a winner", status, 409)
	lucky := strings.ToLower(p.state.NoPrize[0])
	p.do(action{"action": "gift", "player": lucky})
	p.act("undo")
	p.phase("gift")
	p.do(action{"action": "gift", "player": lucky})
	p.want("price of a gift", p.state.Winners[27].Price, 0)
	p.want("gift", p.state.Winners[27].Gift, true)

	// Lot 6 was skipped, not unsold: one quiet round only moves it to the end.
	p.act("start")
	p.want("lot", p.state.Lot.Number, 6)
	p.wait(30 * time.Second)
	p.phase("ready")
	p.act("start")
	p.bid("leopold", 20)
	p.act("sold")
	p.phase("trade")
	p.want("completed", p.state.Completed, 29)
	p.want("winners", len(p.state.Winners), 29)
	p.refused("wrong_phase", action{"action": "start"})

	// The finished auction survives a restart unchanged.
	before := p.state
	p.restart(1000)
	before.NowMS, p.state.NowMS = 0, 0
	if a, b := fmt.Sprintf("%+v", before), fmt.Sprintf("%+v", p.state); a != b {
		t.Fatalf("restart changed the state\nbefore %s\nafter  %s", a, b)
	}
	t.Logf("%d states checked", p.checked)
}
