// Command voices prepares missing auction announcements one at a time.
package main

import (
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/voice"
	"io"
	"os"
	"strconv"
	"strings"
)

func readLots(src io.Reader) ([]voice.Lot, error) {
	r := csv.NewReader(src)
	header, err := r.Read()
	if err != nil {
		return nil, err
	}
	cols := map[string]int{}
	for i, k := range header {
		k = strings.TrimSpace(strings.TrimPrefix(k, "\ufeff"))
		if _, ok := cols[k]; ok {
			return nil, fmt.Errorf("duplicate column %q", k)
		}
		cols[k] = i
	}
	for _, k := range []string{"lot", "name", "wrapped", "clue"} {
		if _, ok := cols[k]; !ok {
			return nil, fmt.Errorf("missing column %s", k)
		}
	}
	var lots []voice.Lot
	seen := map[int]bool{}
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		field := func(k string) string { return strings.TrimSpace(row[cols[k]]) }
		n, err := strconv.Atoi(field("lot"))
		wrapped := field("wrapped")
		if err != nil || n <= 0 || seen[n] || field("name") == "" || (wrapped != "true" && wrapped != "false") {
			return nil, fmt.Errorf("invalid or duplicate lot at record %d", len(lots)+2)
		}
		seen[n] = true
		lots = append(lots, voice.Lot{Number: n, Name: field("name"), Wrapped: wrapped == "true", Clue: field("clue")})
	}
	if len(lots) == 0 {
		return nil, errors.New("no lots")
	}
	return lots, nil
}

func readNames(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	guests, err := auction.LoadGuests(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var names []string
	for _, g := range guests {
		names = append(names, g.Name)
	}
	return names, nil
}

func run(path, playersPath, only string, c voice.Cache) error {
	players, err := readNames(playersPath)
	if err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	lots, err := readLots(f)
	if err != nil {
		return err
	}
	selected := map[string]bool{}
	if only != "" {
		for _, key := range strings.Split(only, ",") {
			selected[strings.TrimSpace(key)] = false
		}
	}
	var lines []voice.Line
	for _, line := range voice.AllLines(lots, players) {
		group, _, _ := strings.Cut(line.Key, "/")
		if _, ok := selected[group]; ok {
			selected[group] = true
		} else if len(selected) > 0 {
			continue
		}
		lines = append(lines, line)
	}
	for key, found := range selected {
		if !found {
			return fmt.Errorf("unknown group %q", key)
		}
	}
	var failures []error
	made := 0
	for i, line := range lines {
		fmt.Printf("[%d/%d] %s ", i+1, len(lines), line.Key)
		fresh, err := c.Ensure(line)
		if err == nil && strings.HasPrefix(line.Key, "prompt/") {
			err = c.FitPrompt(line)
		}
		switch {
		case err != nil:
			fmt.Println("failed")
			failures = append(failures, fmt.Errorf("%s: %w", line.Key, err))
		case fresh:
			made++
			fmt.Println("generated")
		default:
			fmt.Println("cached")
		}
	}
	fmt.Printf("%d generated, %d cached, %d failed\n", made, len(lines)-made-len(failures), len(failures))
	return errors.Join(failures...)
}

func main() {
	path := flag.String("prizes", "prizes.csv", "prize CSV")
	players := flag.String("players", "players.csv", "player CSV")
	only := flag.String("only", "", "comma-separated key groups, e.g. sold,bid (default all)")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*path, *players, *only, voice.Cache{Generator: voice.LlamaTTS{}}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
