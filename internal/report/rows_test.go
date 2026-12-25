package report

import (
	"slices"
	"strings"
	"testing"

	"github.com/Soypete/pedro-auction/internal/auction"
)

func TestUndo(t *testing.T) {
	events := []auction.Event{
		{Type: "init", Players: []auction.Guest{{Name: "Ben"}, {Name: "Ivy"}}, Prizes: []auction.Prize{{Lot: 1, Name: "Box", Wrapped: true, SecretContents: "SECRET"}, {Lot: 2, Name: "Bag"}}},
		{Type: "start", Lot: 1}, {Type: "bid", Player: "ben", Amount: 120}, {Type: "sold", Player: "ben", Price: 120},
		{Type: "transfer", Player: "ben", From: "ivy", Amount: 20}, {Type: "settle", Player: "ben", Price: 120},
		{Type: "mute"}, {Type: "undo"}, {Type: "undo"},
	}
	for i := range events {
		events[i].Seq = i + 1
	}
	rows, err := Replay(events[:6])
	if err != nil {
		t.Fatal(err)
	}
	if rows.History[3][1] != "bid (phone)" {
		t.Fatal(rows.History)
	}
	if !slices.Equal(rows.Items[1], []string{"1", "Box", "Ben", "120", "no", "", "", "Ben"}) || person(rows.People, "Ivy")[6] != "20" {
		t.Fatal(rows)
	}
	rows, err = Replay(events)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows.History) != 10 || rows.History[6][1] != "settle" || rows.History[9][1] != "undo" || person(rows.People, "Ivy")[6] != "0" || person(rows.People, "Ben")[3] != "0" {
		t.Fatal(rows)
	}
	if strings.Join(rows.Items[1], "") != "1Box" {
		t.Fatal(rows.Items)
	}
}

func person(people [][]string, name string) []string {
	for _, p := range people {
		if p[0] == name {
			return p
		}
	}
	return nil
}

func TestGiftAndSteal(t *testing.T) {
	events := []auction.Event{
		{Type: "init", Players: []auction.Guest{{Name: "Ben"}, {Name: "Ivy"}}, Prizes: []auction.Prize{{Lot: 4, Name: "Parcel"}, {Lot: 17, Name: "Box"}}},
		{Type: "start", Lot: 4}, {Type: "gift", Player: "ivy", Lot: 4},
		{Type: "start", Steal: 1}, {Type: "bid", Voice: true, Player: "ben", Amount: 25}, {Type: "sold", Player: "ben", Price: 25},
		{Type: "steal", Player: "ben", From: "ivy", Lot: 4, Price: 25}, {Type: "undo"},
	}
	for i := range events {
		events[i].Seq = i + 1
	}
	rows, err := Replay(events[:7])
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rows.Items[1], []string{"4", "Parcel", "Ivy", "0", "yes", "Ben", "25", "Ben"}) || rows.History[7][2] != "Steal 1" || rows.History[5][1] != "bid (voice)" || person(rows.People, "Ivy")[5] != "25" || person(rows.People, "Ben")[3] != "25" {
		t.Fatal(rows)
	}
	rows, err = Replay(events)
	if err != nil || rows.Items[1][7] != "Ivy" || person(rows.People, "Ivy")[5] != "0" || person(rows.People, "Ben")[3] != "0" {
		t.Fatal(rows, err)
	}
}
