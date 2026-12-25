package auction

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

// seats is the number of players. The payout and the money in play are worked
// out for it, so a list with more or fewer names is refused.
const seats = 29

// startingCash is what each player begins with, in dollars.
const startingCash = 100

const longestName = 12

var guestHeader = []string{"name", "sounds_like"}

// Guest is one line of players.csv: a name, and the other ways speech-to-text
// may write it.
type Guest struct {
	Name       string   `json:"name"`
	SoundsLike []string `json:"sounds_like,omitempty"`
}

func (g Guest) id() string { return strings.ToLower(g.Name) }

// LoadGuests reads players.csv. A name is one word of 2 to 12 plain letters,
// because the microphone matches word by word. Up to three people may share a
// sounds_like word: it then asks the host which one was meant.
func LoadGuests(r io.Reader) ([]Guest, error) {
	in := bufio.NewReader(r)
	if bom, _ := in.Peek(3); string(bom) == "\ufeff" {
		in.Discard(3)
	}
	rows := csv.NewReader(in)
	rows.FieldsPerRecord = -1 // sounds_like may be left out
	header, err := rows.Read()
	if errors.Is(err, io.EOF) {
		return nil, errors.New("the file is empty")
	}
	if err != nil {
		return nil, err
	}
	if !slices.Equal(header, guestHeader) && !slices.Equal(header, guestHeader[:1]) {
		return nil, fmt.Errorf("header is %q, want %q", strings.Join(header, ","), strings.Join(guestHeader, ","))
	}
	var guests []Guest
	seen := map[string]bool{}
	for {
		row, err := rows.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		g, err := parseGuest(row)
		if err == nil && seen[g.id()] {
			err = fmt.Errorf("%s is there twice; use a nickname for one of them", g.Name)
		}
		if err != nil {
			line, _ := rows.FieldPos(0)
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		seen[g.id()] = true
		guests = append(guests, g)
	}
	if len(guests) != seats {
		return nil, fmt.Errorf("%d players, want %d", len(guests), seats)
	}
	return guests, nil
}

// LoadGuestsFile is LoadGuests for a file, which its errors name.
func LoadGuestsFile(path string) ([]Guest, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	guests, err := LoadGuests(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return guests, nil
}

func parseGuest(row []string) (Guest, error) {
	if len(row) > len(guestHeader) {
		return Guest{}, errors.New("too many commas; put spaces between the sounds_like words")
	}
	g := Guest{Name: strings.TrimSpace(row[0])}
	if len(g.Name) < 2 || !plainWord(strings.ToLower(g.Name)) {
		return Guest{}, fmt.Errorf("name is %q, want one word of 2 to %d letters a to z", g.Name, longestName)
	}
	for _, w := range strings.Fields(strings.ToLower(strings.Join(row[1:], ""))) {
		if !plainWord(w) {
			return Guest{}, fmt.Errorf("%s: sounds_like has %q, want words of up to %d letters a to z with spaces between", g.Name, w, longestName)
		}
		if w != g.id() && !slices.Contains(g.SoundsLike, w) {
			g.SoundsLike = append(g.SoundsLike, w)
		}
	}
	return g, nil
}

func plainWord(w string) bool {
	return w != "" && len(w) <= longestName && strings.Trim(w, "abcdefghijklmnopqrstuvwxyz") == ""
}

// Seat gives every guest an id and the starting cash.
func Seat(guests []Guest) []Player {
	ps := make([]Player, 0, len(guests))
	for _, g := range guests {
		ps = append(ps, Player{ID: g.id(), Name: g.Name, SoundsLike: g.SoundsLike, Balance: startingCash})
	}
	return ps
}
