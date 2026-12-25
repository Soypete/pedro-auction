// Package auctiontest gives other packages' tests the invented players of the
// sample players.csv.
package auctiontest

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Soypete/pedro-auction/internal/auction"
)

// File is the sample list at the top of the repository.
func File() string {
	_, here, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(here), "../../players.csv")
}

// Guests reads the sample list.
func Guests(t testing.TB) []auction.Guest {
	t.Helper()
	f, err := os.Open(File())
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	guests, err := auction.LoadGuests(f)
	if err != nil {
		t.Fatal(err)
	}
	return guests
}

// Players are the same people as an auction has them at its start.
func Players(t testing.TB) []auction.Player {
	t.Helper()
	return auction.Seat(Guests(t))
}
