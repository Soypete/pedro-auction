package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/Soypete/pedro-auction/internal/listen"
)

// Score every emitted clip, including unexpected names alongside correct
// ones. Tied suggestions from one clip are not two automatic bids.
func scoreMulti(ctx context.Context, c *listen.Client, people *listen.Roster, data []byte, verbose bool) {
	type score struct{ trials, all, one, none, wrong, louder int }
	groups := map[string]*score{}
	dec := json.NewDecoder(bytes.NewReader(data))
	unsafe := false
	for dec.More() {
		var x struct {
			Kind  string
			Names []string
			Clips [][]byte
		}
		if err := dec.Decode(&x); err != nil {
			log.Fatal(err)
		}
		s := groups[x.Kind]
		if s == nil {
			s = &score{}
			groups[x.Kind] = s
		}
		s.trials++
		found := map[string]bool{}
		var transcripts []string
		for _, clip := range x.Clips {
			text, err := c.Transcribe(ctx, clip)
			if err != nil {
				log.Fatal(err)
			}
			transcripts = append(transcripts, text)
			if !listen.Pedro(text) {
				for _, id := range people.Names(text) {
					found[id] = true
				}
			}
		}
		if x.Kind == "conversation" {
			fmt.Printf("60s conversation: %d clips, %d recognized names\n", len(x.Clips), len(found))
		}
		for i, name := range x.Names {
			x.Names[i] = strings.ToLower(name)
		}
		wrong := false
		for id := range found {
			if !slices.Contains(x.Names, id) {
				wrong = true
			}
		}
		if wrong || (verbose && len(found) != len(x.Names)) {
			fmt.Printf("%s %v: %q => %v\n", x.Kind, x.Names, transcripts, found)
		}
		switch {
		case wrong:
			s.wrong++
			unsafe = true
		case len(found) == 0:
			s.none++
		case len(found) == len(x.Names):
			s.all++
		default:
			s.one++
			if found[x.Names[0]] {
				s.louder++
			}
		}
	}
	if s := groups["conversation"]; s == nil || s.trials != 1 {
		log.Fatal("missing conversation")
	}
	for _, kind := range []string{"chatter-15", "chatter-8", "same", "louder", "gap300", "gap900"} {
		s := groups[kind]
		if s == nil || s.trials != 10 {
			log.Fatal("incomplete group: ", kind)
		}
		fmt.Printf("%-12s all %d, partial %d, missed %d, WRONG %d", kind, s.all, s.one, s.none, s.wrong)
		if kind == "louder" {
			fmt.Printf(" (louder alone %d)", s.louder)
		}
		fmt.Println()
	}
	if unsafe {
		log.Fatal("unexpected names in mixed audio")
	}
}
