package report

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/auctiontest"
	"github.com/Soypete/pedro-auction/internal/server"
)

type memoryLog struct{ err error }

func (m *memoryLog) Append(...auction.Event) error { return m.err }

func testAuction(t *testing.T, r *Recorder) *server.Auction {
	t.Helper()
	a, err := server.New(r, nil, server.Setup{Players: auctiontest.Guests(t), Prizes: []auction.Prize{{Lot: 1, Name: "Box"}}}, func() int64 { return 1234 })
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestSlowWriterCoalescesWithoutBlockingBids(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var sizes []int
	durable := &memoryLog{}
	r := start(durable, nil, func(events []auction.Event) error {
		if len(sizes) == 0 {
			close(entered)
			<-release
		}
		sizes = append(sizes, len(events))
		return nil
	}, func(err error) { t.Error(err) })
	a := testAuction(t, r)
	<-entered
	done := make(chan error, 1)
	go func() {
		if err := a.Do(auction.Command{Action: "start"}); err != nil {
			done <- err
			return
		}
		done <- a.Do(auction.Command{Action: "bid", Player: "ben", Amount: 25})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(time.Second):
		close(release)
		t.Fatal("bid waited for CSV")
	}
	durable.err = errors.New("log full")
	if err := a.Do(auction.Command{Action: "sold"}); err == nil {
		t.Error("accepted failed commit")
	}
	close(release)
	r.Close()
	if !slices.Equal(sizes, []int{1, 3}) {
		t.Fatal(sizes)
	}
}

func TestUnwritableFolderAndRecovery(t *testing.T) {
	// A regular file in place of the folder fails even under a privileged test user.
	dir := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(dir, nil, 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "auction.jsonl")
	results := make(chan error, 4)
	warnings := 0
	r := start(&memoryLog{}, nil, func(events []auction.Event) error {
		err := Write(path, events)
		results <- err
		return err
	}, func(error) { warnings++ })
	defer r.Close()
	a := testAuction(t, r)
	if <-results == nil {
		t.Fatal("expected write failure")
	}
	for _, cmd := range []auction.Command{{Action: "start"}, {Action: "bid", Player: "ben", Amount: 25}} {
		if err := a.Do(cmd); err != nil {
			t.Fatal(err)
		}
		if <-results == nil {
			t.Fatal("expected write failure")
		}
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := a.Do(auction.Command{Action: "sold"}); err != nil {
		t.Fatal(err)
	}
	if err := <-results; err != nil {
		t.Fatal(err)
	}
	r.Close()
	if warnings != 1 {
		t.Fatal(warnings)
	}
	for _, file := range Paths(path) {
		if _, err := os.Stat(file); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLiteral(t *testing.T) {
	for _, s := range []string{"=1+1", "+cmd", "-42", "@SUM(A1)", " \t=cmd", "\rtext", "\ufeff=1", "＠foo"} {
		if literal(s) != "'"+s {
			t.Error(s)
		}
	}
	if literal("two, three") != "two, three" {
		t.Fatal("ordinary text changed")
	}
}
