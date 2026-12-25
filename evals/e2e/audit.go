// Reconcile the final browser snapshots and disk reports with every committed event.
package main

import (
	"encoding/csv"
	"encoding/json"
	"log"
	"os"
	"reflect"
	"strconv"
	"strings"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/report"
)

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func require(ok bool, what string, n int) {
	if !ok {
		log.Fatalf("%s mismatch at %d", what, n)
	}
}

func main() {
	log.SetFlags(0)
	var pages struct {
		Phone auction.Host
		Room  auction.Room
	}
	must(json.NewDecoder(os.Stdin).Decode(&pages))
	path := os.Args[1]
	tables := [][][]string{}
	for _, p := range report.Paths(path) {
		f, e := os.Open(p)
		must(e)
		rows, e := csv.NewReader(f).ReadAll()
		must(e)
		must(f.Close())
		tables = append(tables, rows)
	}
	items, people, h := tables[0], tables[1], tables[2]
	f, e := os.Open(path)
	must(e)
	defer f.Close()
	d := json.NewDecoder(f)
	s := auction.NewState()
	i := 0
	for d.More() {
		i++
		var event auction.Event
		must(d.Decode(&event))
		require(event.Seq == i, "sequence", i)
		s = auction.Apply(s, event)
		total := s.Bank + s.Pot
		for _, p := range s.Players {
			require(p.Balance >= 0, "negative cash", i)
			total += p.Balance
		}
		require(total == 3600 && s.Bank >= 0 && s.Pot >= 0, "cash", i)
		require(i < len(h) && h[i][6] == strconv.Itoa(s.Pot) && h[i][7] == strconv.Itoa(s.Bank) && h[i][8] == "3600", "history", i)
	}
	require(len(h) == i+1 && len(items) == 30 && len(people) == 30 && len(s.Winners) == 29, "row count", i)
	require(reflect.DeepEqual(pages.Room.Winners, s.Winners) && reflect.DeepEqual(pages.Phone.Winners, s.Winners), "screen winners", i)
	require(pages.Room.Pot == s.Pot && pages.Phone.Pot == s.Pot && pages.Phone.Bank == s.Bank && reflect.DeepEqual(auction.HostView(s, 0).Players, pages.Phone.Players), "screen cash", i)
	names := map[string]string{}
	for _, p := range s.Players {
		names[p.ID] = p.Name
	}
	held := map[string][]string{}
	for j, row := range items[1:] {
		n := j + 1
		found := false
		for _, w := range s.Winners {
			if w.Lot != n {
				continue
			}
			found = true
			buyer, thief, cost, gift := w.Player, "", "", "no"
			if w.Gift {
				gift = "yes"
			}
			if w.StolenFrom != "" {
				buyer, thief, cost = w.StolenFrom, names[w.Player], strconv.Itoa(w.StolenFor)
			}
			require(reflect.DeepEqual(row, []string{strconv.Itoa(n), w.Name, names[buyer], strconv.Itoa(w.Price), gift, thief, cost, names[w.Player]}), "item", n)
			held[w.Player] = append(held[w.Player], row[0])
		}
		require(found, "missing item", n)
	}
	for j, p := range s.Players {
		row := people[j+1]
		require(row[0] == p.Name && row[1] == strconv.Itoa(p.Balance) && row[2] == strings.Join(held[p.ID], "; "), "person", j+1)
	}
}
