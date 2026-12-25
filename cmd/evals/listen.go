package main

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Soypete/pedro-auction/internal/listen"
	"github.com/Soypete/pedro-auction/internal/voice"
)

type clip struct {
	key     string
	want    int // zero means no suggestion
	samples []float64
}

type counts struct{ Correct, Wrong, Missing int }
type listenReport struct {
	counts
	Levels                         map[string]*counts
	MissingClips                   []string
	WrongRate, MedianMS, SlowestMS float64
	Seed                           int64
}

func loadClips(cache voice.Cache, lines []voice.Line) ([]clip, []string) {
	var clips []clip
	missing := []string{}
	for _, line := range lines {
		group, id, _ := strings.Cut(line.Key, "/")
		var want int
		switch group {
		case "bid":
			want, _ = strconv.Atoi(id)

		case "name", "sold", "payout":
		default:
			continue
		}
		path, ok := cache.Path(line)
		if !ok {
			missing = append(missing, line.Key)
			continue
		}
		samples, err := readPCM(path)
		if err != nil || len(samples) == 0 {
			missing = append(missing, line.Key)
			continue
		}
		clips = append(clips, clip{line.Key, want, samples})
	}
	return clips, missing
}

// Sample each category separately, independent of cache availability.
func selectLines(lines []voice.Line, mode string, full bool, seed int64) []voice.Line {
	groups := map[string][]voice.Line{}
	for _, line := range lines {
		group, id, _ := strings.Cut(line.Key, "/")
		if group == "bid" && mode == "listen" {
			n, _ := strconv.Atoi(id)
			if n < 20 || n > 300 {
				continue
			}
		}
		groups[group] = append(groups[group], line)
	}
	limits := map[string]int{"name": 3, "sold": 3, "bid": 10, "payout": 4}
	if mode == "names" {
		limits = map[string]int{"name": 29, "sold": 1, "bid": 1}
	}
	rng := rand.New(rand.NewSource(seed))
	var out []voice.Line
	for _, group := range []string{"name", "sold", "bid", "payout"} {
		n := limits[group]
		if n == 0 {
			continue
		}
		pool := groups[group]
		if !full && len(pool) > n {
			rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
			pool = pool[:n]
		}
		out = append(out, pool...)
	}
	return out
}

func score(ctx context.Context, c *listen.Client, names *listen.Roster, cache voice.Cache, lines []voice.Line, seed int64, mode string, full bool) (listenReport, error) {
	clips, missing := loadClips(cache, selectLines(lines, mode, full, seed))
	r := listenReport{Levels: map[string]*counts{}, MissingClips: missing, Seed: seed}
	if len(clips) < 2 {
		return r, fmt.Errorf("need at least two usable cached clips to mix")
	}
	rng := rand.New(rand.NewSource(seed))
	var times []float64
	for i, item := range clips {
		other := clips[(i+1+rng.Intn(len(clips)-1))%len(clips)]
		noiseSeed := rng.Int63()
		levels := []float64{0, .15, .4}
		if mode == "names" && !full {
			levels = []float64{0, .15}
			if !strings.HasPrefix(item.key, "name/") {
				levels = levels[:1]
			}
		}
		fmt.Fprintf(os.Stderr, "%s %d/%d %s\n", mode, i+1, len(clips), item.key)
		for _, level := range levels {
			wav := mix(item.samples, other.samples, noiseSeed, level)
			start := time.Now()
			text, err := c.Transcribe(ctx, wav)
			if err != nil {
				return r, fmt.Errorf("%s mix %g: %w", item.key, level, err)
			}
			got, _ := listen.Amount(text)
			correct, absent := got == item.want, got == 0
			if mode == "names" {
				ids := names.Names(text)
				want, isName := strings.CutPrefix(item.key, "name/")
				if !isName {
					want = ""
				}
				absent = len(ids) == 0
				correct = absent && want == "" || !absent && ids[0] == want
			}
			times = append(times, float64(time.Since(start))/float64(time.Millisecond))
			key := fmt.Sprintf("%g", level)
			if r.Levels[key] == nil {
				r.Levels[key] = &counts{}
			}
			for _, bucket := range []*counts{&r.counts, r.Levels[key]} {
				switch {
				case correct:
					bucket.Correct++
				case absent:
					bucket.Missing++
				default:
					bucket.Wrong++
				}
			}
		}
	}
	slices.Sort(times)
	n := len(times)
	r.MedianMS = (times[(n-1)/2] + times[n/2]) / 2
	r.SlowestMS = times[n-1]
	r.WrongRate = float64(r.Wrong) / float64(n)
	if len(missing) > 0 {
		return r, fmt.Errorf("%d missing or invalid cache entries", len(missing))
	}
	return r, nil
}
