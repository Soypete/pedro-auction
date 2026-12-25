package main

import (
	"bytes"
	"encoding/csv"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/auctiontest"
	"github.com/Soypete/pedro-auction/internal/eventlog"
	"github.com/Soypete/pedro-auction/internal/report"
	"github.com/Soypete/pedro-auction/internal/server"
)

func readCSV(t *testing.T, path string) [][]string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("PRIVATE_MARKER")) {
		t.Fatal("wrapped contents exposed")
	}
	rows, err := csv.NewReader(bytes.NewReader(b)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestAuctionReports(t *testing.T) {
	path := filepath.Join(t.TempDir(), "party.jsonl")
	files := report.Paths(path)
	prizes, err := loadPrizes("prizes.csv")
	if err != nil {
		t.Fatal(err)
	}
	prizes[1].Name = "=hello, \"world\""
	prizes[1].SecretContents = "PRIVATE_MARKER"
	now := int64(1700000000000)
	open := func() (*server.Auction, func()) {
		log, events, err := eventlog.Open[auction.Event](path)
		if err != nil {
			t.Fatal(err)
		}
		recorder := report.New(path, log, events)
		a, err := server.New(recorder, events, server.Setup{Players: auctiontest.Guests(t), Prizes: prizes, Steals: []int{8, 16, 24}}, func() int64 { now++; return now })
		if err != nil {
			t.Fatal(err)
		}
		return a, func() {
			recorder.Close()
			if err := log.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
	_, closeAuction := open()
	closeAuction()
	initial := readCSV(t, files[0])
	if len(initial) != 30 || initial[2][1] != "'"+prizes[1].Name || strings.Join(initial[2][2:], "") != "" {
		t.Fatal(initial)
	}
	a, closeAuction := open()
	do := func(c auction.Command) {
		t.Helper()
		if err := a.Do(c); err != nil {
			t.Fatal(c, err)
		}
	}
	act := func(action string) { do(auction.Command{Action: action}) }
	players := auctiontest.Players(t)
	for i, p := range players {
		n := i + 1
		act("start")
		do(auction.Command{Action: "bid", Player: p.ID, Amount: 60})
		act("sold")
		if n%5 == 0 {
			act("payout")
			if n == 5 {
				act("undo")
				act("payout")
			}
			act("continue")
		}
		if n%8 == 0 {
			act("start")
			do(auction.Command{Action: "bid", Player: p.ID, Amount: 25})
			act("sold")
			do(auction.Command{Action: "steal", Lot: n / 8})
		}
	}
	if err := report.Rebuild(path); !errors.Is(err, eventlog.ErrLocked) {
		t.Fatal(err)
	}
	closeAuction()
	items, people, history := readCSV(t, files[0]), readCSV(t, files[1]), readCSV(t, files[2])
	if len(items) != 30 || len(people) != 30 || len(history) != 1+1+29*3+5*2+2+3*4 {
		t.Fatal(len(items), len(people), len(history))
	}
	for i := 1; i <= 3; i++ {
		holder := players[i*8-1].Name
		if !slices.Equal(items[i][2:], []string{players[i-1].Name, "60", "no", holder, "25", holder}) || people[i][5] != "25" || people[i*8][3] != "85" || people[i*8][2] != strconv.Itoa(i)+"; "+strconv.Itoa(i*8) {
			t.Fatal(items[i], people[i], people[i*8])
		}
	}
	value := func(s string) int {
		n, err := strconv.Atoi(s)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	last := history[len(history)-1]
	total := value(last[6]) + value(last[7])
	for _, row := range people[1:] {
		total += value(row[1])
		if row[4] != "50" {
			t.Fatal(row)
		}
	}
	if total != 3600 {
		t.Fatal(total)
	}
	for _, row := range history[1:] {
		if row[8] != "3600" {
			t.Fatal(row)
		}
	}
	for _, file := range files {
		if err := os.WriteFile(file, []byte("damaged"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	_, closeAuction = open()
	closeAuction()
	check := func() {
		for i, table := range [][][]string{items, people, history} {
			if !reflect.DeepEqual(readCSV(t, files[i]), table) {
				t.Fatal("rebuild mismatch", files[i])
			}
		}
	}
	check()
	for _, file := range files {
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}
	if err := report.Rebuild(path); err != nil {
		t.Fatal(err)
	}
	check()
	backup, err := eventlog.Archive(path, time.UnixMilli(now), files...)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(file, err)
		}
		readCSV(t, file+strings.TrimPrefix(backup, path))
	}
}

func TestReportDoesNotRepairOrCreateLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.jsonl")
	if err := report.Rebuild(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	data := "{\"type\":\"init\",\"seq\":1}\n{\"seq\":"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := report.Rebuild(path); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != data {
		t.Fatal(err, string(b))
	}
}

func TestArchiveProtectsExistingCSVBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "party.jsonl")
	files := report.Paths(path)
	now := time.Now()
	prior := files[1] + "." + now.Format("20060102-150405") + ".bak"
	for _, file := range []string{path, files[0], files[1], prior} {
		if err := os.WriteFile(file, []byte(file), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := eventlog.Archive(path, now, files...); err == nil {
		t.Fatal("expected collision")
	}
	for _, file := range []string{path, files[0], files[1], prior} {
		if b, err := os.ReadFile(file); err != nil || string(b) != file {
			t.Fatal(file, err)
		}
	}
}
