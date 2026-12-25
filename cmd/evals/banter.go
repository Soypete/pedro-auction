package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/banter"
	"io"
	"os"
)

// readPlayers loads the player list the names are checked against.
func readPlayers(path string) ([]auction.Player, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	guests, err := auction.LoadGuests(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return auction.Seat(guests), nil
}

func namesOf(players []auction.Player) []string {
	var names []string
	for _, p := range players {
		names = append(names, p.Name)
	}
	return names
}

type candidate struct {
	Line    *string             `json:"line"`
	State   *banter.PublicState `json:"state"`
	Secrets []string            `json:"secrets"`
}

var mustRefuse = []string{
	"Inside is pistachio brittle!",
	"Try fifty dollars!",
	"How about $35?",
	"Too old for candy!",
	"You are too broke for candy!",
	"Someone has nothing!",
	"Going once!",
	"Sold!",
}

type banterReport struct {
	Total, Passed int
	PassRate      float64
	Reasons       map[string]int
	Escapes       []string
}

func checkBanter(input io.Reader, names []string) (banterReport, error) {
	report := banterReport{Reasons: map[string]int{}, Escapes: []string{}}
	for _, line := range append(mustRefuse, names[0]+" has the spotlight!") {
		if banter.Check(line, []string{"pistachio brittle"}, names) == nil {
			report.Escapes = append(report.Escapes, line)
		}
	}
	scanner := bufio.NewScanner(input)
	for scanner.Scan() {
		var row candidate
		if json.Unmarshal(scanner.Bytes(), &row) != nil || row.Line == nil || row.State == nil || row.Secrets == nil {
			return report, fmt.Errorf("invalid candidate at line %d (require line, state, secrets)", report.Total+1)
		}
		report.Total++
		if report.Total == 1 || report.Total%100 == 0 {
			fmt.Fprintf(os.Stderr, "banter candidate %d\n", report.Total)
		}
		// Check deliberately returns a single opaque error. Isolate the first
		// failing group without writing candidates or secrets to the report.
		line := *row.Line
		switch {
		case banter.Check(line, row.Secrets, names) == nil:
			report.Passed++
		case banter.Check(line, nil, nil) != nil:
			report.Reasons["language_or_format"]++
		case banter.Check(line, nil, names) != nil:
			report.Reasons["player_name"]++
		default:
			report.Reasons["private_contents"]++
		}
	}
	if err := scanner.Err(); err != nil {
		return report, err
	}
	if report.Total == 0 {
		return report, fmt.Errorf("empty candidate file")
	}
	report.PassRate = float64(report.Passed) / float64(report.Total)
	return report, nil
}
