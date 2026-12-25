package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/Soypete/pedro-auction/internal/listen"
	"github.com/Soypete/pedro-auction/internal/voice"
	"math"
	"os"
	"path/filepath"
	"time"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Println(`go run ./cmd/evals listen [-url http://127.0.0.1:9931] [-model lfm3-audio-2b] [-cache cache/voice] [-seed 1] [-max-wrong 0.02]
  Transcribe cached bids and non-bids clean and at two interference levels.
  Default samples 20 clips. Use -full for every clip without the minute deadline.
go run ./cmd/evals names [same flags as listen]
  Check every player clean and mixed, plus sold and bid controls. -full adds all controls and both mix levels.
  Wrong rate is wrong suggestions / all trials. Missing cache entries fail the run.
go run ./cmd/evals banter -input lines.jsonl [-min-pass 1]
  Check JSONL {"line":"...","state":{},"secrets":[]} with public banter.PublicState
  and still-private contents. Any must-refuse escape fails the run.
Reports go to data/evals/{listen,banter}.json. Thresholds are fractions from 0 to 1.`)
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		usage()
		return nil
	}
	mode := args[0]
	fs := flag.NewFlagSet(mode, flag.ContinueOnError)
	var threshold float64
	roster := fs.String("players", "players.csv", "player list")
	var evaluate func() (any, bool, error)
	switch mode {
	case "listen", "names":
		full := fs.Bool("full", false, "all clips and levels, no overall time limit")
		url := fs.String("url", "http://127.0.0.1:9931", "loopback transcription base URL")
		model := fs.String("model", "lfm3-audio-2b", "transcription model")
		dir := fs.String("cache", "cache/voice", "voice cache directory")
		seed := fs.Int64("seed", 1, "interference seed")
		fs.Float64Var(&threshold, "max-wrong", .02, "maximum wrong fraction")
		evaluate = func() (any, bool, error) {
			people, err := readPlayers(*roster)
			if err != nil {
				return nil, false, err
			}
			names, err := listen.NewRoster(people)
			if err != nil {
				return nil, false, err
			}
			c, err := listen.NewClient(*url, *model, "")
			if err != nil {
				return nil, false, err
			}
			ctx := context.Background()
			if !*full {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, time.Minute)
				defer cancel()
			}
			r, err := score(ctx, c, names, voice.Cache{Dir: *dir}, voice.AllLines(nil, namesOf(people)), *seed, mode, *full)
			return r, r.WrongRate <= threshold, err
		}
	case "banter":
		path := fs.String("input", "", "candidate JSONL (required)")
		fs.Float64Var(&threshold, "min-pass", 1, "minimum passing fraction")
		evaluate = func() (any, bool, error) {
			if *path == "" {
				return nil, false, errors.New("give the lines to check with -input; see go run ./cmd/evals -h")
			}
			people, err := readPlayers(*roster)
			if err != nil {
				return nil, false, err
			}
			f, err := os.Open(*path)
			if err != nil {
				return nil, false, err
			}
			defer f.Close()
			r, err := checkBanter(f, namesOf(people))
			return r, r.PassRate >= threshold && len(r.Escapes) == 0, err
		}
	default:
		usage()
		return fmt.Errorf("unknown eval %q", mode)
	}
	if err := fs.Parse(args[1:]); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || math.IsNaN(threshold) || threshold < 0 || threshold > 1 {
		return fmt.Errorf("expected flags and a threshold in [0,1]")
	}
	result, pass, evalErr := evaluate()
	if result == nil {
		return evalErr
	}
	report := struct {
		Result    any
		Threshold float64
		OK        bool
		Error     string `json:",omitempty"`
	}{Result: result, Threshold: threshold, OK: pass && evalErr == nil}
	if evalErr != nil {
		report.Error = evalErr.Error()
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll("data/evals", 0755); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join("data/evals", mode+".json"), append(data, '\n'), 0644); err != nil {
		return err
	}
	fmt.Println(string(data))
	if evalErr != nil {
		return evalErr
	}
	if !pass {
		return fmt.Errorf("%s failed acceptance checks", mode)
	}
	return nil
}
