package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"slices"

	"github.com/Soypete/pedro-auction/internal/listen"
)

type roomSample struct {
	sample
	SNR, Caps int
	Delay     *int
}

type roomScore struct {
	scores
	delays              []int
	caps, clips, splits int
}

func (s *roomScore) record(x roomSample, ids []string) {
	s.add(x.sample, ids)
	if x.Delay != nil {
		s.delays = append(s.delays, *x.Delay)
	}
	if len(x.Clips) > 1 {
		s.splits++
	}
	s.caps += x.Caps
	s.clips += len(x.Clips)
}

func (s *roomScore) summary() string {
	slices.Sort(s.delays)
	median := "n/a"
	if n := len(s.delays); n > 0 {
		median = fmt.Sprintf("%dms", (s.delays[(n-1)/2]+s.delays[n/2])/2)
	}
	return fmt.Sprintf("%6s  %d/%d caps  %d splits  %d/%d/%d", median, s.caps, s.clips, s.splits, s.right, s.wrong, s.missed)
}

func scoreRoom(ctx context.Context, c *listen.Client, people *listen.Roster, data []byte, dev bool) {
	dec := json.NewDecoder(bytes.NewReader(data))
	groups := map[string]*roomScore{}
	var order []string
	trials := 0
	for dec.More() {
		var x roomSample
		if err := dec.Decode(&x); err != nil {
			log.Fatal(err)
		}
		var ids []string
		for _, clip := range x.Clips {
			text, err := c.Transcribe(ctx, clip)
			if err != nil {
				log.Fatal(err)
			}
			ids = append(ids, people.Names(text)...)
		}
		group := fmt.Sprintf("%s %ddB", x.Kind, x.SNR)
		trials++
		cohort := "Development"
		if x.Voice == "Junior" || x.Voice == "Karen" {
			cohort = "Holdout"
		}
		for _, label := range []string{group, cohort, "All"} {
			if groups[label] == nil {
				groups[label] = &roomScore{}
				if label == group {
					fmt.Fprintln(os.Stderr, group)
					order = append(order, group)
				}
			}
			groups[label].record(x, ids)
		}
	}
	want := 72
	order = append(order, "Development")
	if dev {
		want = 36
	} else {
		order = append(order, "Holdout", "All")
	}
	if trials != want {
		log.Fatal("incomplete room trials")
	}
	fmt.Println("Median end-to-send delay, capped / emitted, splits, right / WRONG / missed")
	for _, label := range order {
		fmt.Printf("%-13s %s\n", label, groups[label].summary())
	}
}
