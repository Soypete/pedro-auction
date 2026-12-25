// Command mic measures synthetic calls through the browser detector, local
// transcription service and production name matcher. No live audio is read.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/listen"
)

type sample struct {
	Voice, Kind, Name string
	Counts            [5]int
	Clips             [][]byte
}

type scores struct {
	right, wrong, missed int
	detected, split      [5]int
}

func (s *scores) add(x sample, ids []string) {
	for i, n := range x.Counts {
		if n > 0 {
			s.detected[i]++
		}
		if n > 1 {
			s.split[i]++
		}
	}
	switch {
	case slices.Contains(ids, strings.ToLower(x.Name)):
		s.right++
	case len(ids) > 0:
		s.wrong++
	default:
		s.missed++
	}
}

func (s scores) print(label string) {
	fmt.Printf("%s: %d right / %d WRONG / %d missed\n", label, s.right, s.wrong, s.missed)
	fmt.Println("  detected / split at -20 -30 -38 -44 -50 dB:", s.detected, s.split)
}

func roster(path string) (*listen.Roster, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	guests, err := auction.LoadGuests(f)
	if err != nil {
		return nil, err
	}
	return listen.NewRoster(auction.Seat(guests))
}

func main() {
	multi := flag.Bool("multi", false, "replay overlapping calls, shouts over conversation and a minute of chatter")
	room := flag.Bool("room", false, "measure endpoint timing and recognition in noisy rooms")
	dev := flag.Bool("dev", false, "Daniel and Samantha only, show fixture misses")
	url := flag.String("url", "http://127.0.0.1:9931", "local STT base URL")
	flag.Parse()
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 57*time.Second)
	defer cancel()
	c, err := listen.NewClient(*url, "lfm3-audio-2b", "")
	if err != nil {
		log.Fatal(err)
	}
	people, err := roster("players.csv")
	if err != nil {
		log.Fatal(err)
	}
	if clips, _ := filepath.Glob("evals/mic/wav/*.wav"); len(clips) == 0 {
		log.Fatal("no recordings; make them with make mic-clips")
	}
	script := "evals/mic/detect.mjs"
	if *multi {
		script = "evals/mic/multi.mjs"
	} else if *room {
		script = "evals/mic/room.mjs"
	}
	cmd := exec.CommandContext(ctx, "node", script)
	if *dev {
		cmd.Args = append(cmd.Args, "-dev")
	}
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	if err != nil {
		log.Fatal(err)
	}
	if *multi {
		scoreMulti(ctx, c, people, data, *dev)
		fmt.Println("Elapsed", time.Since(start).Round(time.Millisecond))
		return
	}
	if *room {
		scoreRoom(ctx, c, people, data, *dev)
		return
	}
	var development, held, all scores
	groups := map[string]*scores{}
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var x sample
		if err := dec.Decode(&x); err != nil {
			log.Fatal(err)
		}
		group := x.Voice + " " + x.Kind
		if groups[group] == nil {
			groups[group] = &scores{}
			fmt.Fprintln(os.Stderr, group)
		}
		var ids []string
		var text string
		for _, clip := range x.Clips {
			text, err = c.Transcribe(ctx, clip)
			if err != nil {
				log.Fatal(err)
			}
			ids = append(ids, people.Names(text)...)
		}
		if *dev && !slices.Contains(ids, strings.ToLower(x.Name)) {
			fmt.Fprintf(os.Stderr, "%s %s: %q => %v\n", group, x.Name, text, ids)
		}
		groups[group].add(x, ids)
		all.add(x, ids)
		if x.Voice == "Karen" || x.Voice == "Junior" {
			held.add(x, ids)
		} else {
			development.add(x, ids)
		}
	}
	for _, key := range []string{"Daniel bare", "Daniel twenty", "Samantha bare", "Samantha its", "Karen bare", "Junior bare"} {
		if *dev && (key == "Karen bare" || key == "Junior bare") {
			continue
		}
		s := groups[key]
		if s == nil || s.right+s.wrong+s.missed != 29 {
			log.Fatal("incomplete group: ", key)
		}
		s.print(key)
	}
	development.print("Development")
	if !*dev {
		held.print("Holdout")
		all.print("All")
	}
	f, err := os.Open("evals/mic/chatter.txt")
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	total, falseHits := 0, 0
	for scanner.Scan() {
		total++
		if ids := people.Names(scanner.Text()); len(ids) > 0 {
			falseHits++
			fmt.Println("false suggestion:", scanner.Text(), ids)
		}
	}
	if err := scanner.Err(); err != nil {
		log.Fatal(err)
	}
	if total < 40 {
		log.Fatal("incomplete chatter set")
	}
	fmt.Printf("Chatter (text): %d/%d false suggestions. Elapsed %s\n", falseHits, total, time.Since(start).Round(time.Millisecond))
}
