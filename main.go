// Command candy-auctioneer runs the family candy auction: the host page, the TV
// page and the auction itself, in one binary.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/banter"
	"github.com/Soypete/pedro-auction/internal/eventlog"
	speech "github.com/Soypete/pedro-auction/internal/listen"
	"github.com/Soypete/pedro-auction/internal/report"
	"github.com/Soypete/pedro-auction/internal/server"
	"github.com/Soypete/pedro-auction/internal/voice"
	"github.com/Soypete/pedro-auction/web"
)

// tickInterval is how often the clock is checked; the TV shows whole seconds.
const tickInterval = 100 * time.Millisecond

type options struct {
	steals                   []int
	sttURL                   string
	addr, prizes, log, voice string
	players, published       string
	containerHost            string
	fresh, phone, pi, show   bool
	thinking                 string
	model                    banter.Model
}

func main() {
	var o options
	flag.StringVar(&o.addr, "addr", "127.0.0.1:8080", "address to listen on; must be this computer's own unless -phone is set")
	flag.StringVar(&o.prizes, "prizes", "prizes.csv", "prize list, read only when a new auction starts")
	flag.StringVar(&o.players, "players", "players.csv", "player list, read only when a new auction starts")
	flag.StringVar(&o.log, "log", "data/auction.jsonl", "event log; an existing one is resumed")
	flag.BoolVar(&o.fresh, "new", false, "start a new auction; an existing log is renamed to a backup, never deleted")
	flag.StringVar(&o.voice, "voice", "cache/voice", "directory of cached voice clips")
	flag.StringVar(&o.model.URL, "model-url", "", "OpenAI-compatible API base URL for the jokes and Ask Pedro (empty disables both)")
	flag.StringVar(&o.model.Name, "model", banter.DefaultModel, "model name at -model-url")
	flag.BoolVar(&o.phone, "phone", false, "also listen on the network, and show a link that makes a phone the host")
	flag.StringVar(&o.sttURL, "stt-url", "", "speech server base URL, on this computer only (empty hides the TV microphone)")
	flag.StringVar(&o.containerHost, "container-host", "", "inside a container, its name for the computer it runs on, such as host.containers.internal; allowed in -stt-url")
	flag.StringVar(&o.published, "published", "", "inside a container, the address:port list people open; everybody then needs the host key")
	flag.BoolVar(&o.pi, "pi", false, "run Pedro (Pi), the auctioneer; needs scripts/pi.sh and -model-url")
	flag.BoolVar(&o.show, "show", true, "with -pi: Pedro runs the auction. false: the host does, and Pedro only answers")
	flag.StringVar(&o.thinking, "thinking", "off", "how much Pi thinks about the host's requests: off, minimal, low, medium or high")
	schedule := flag.String("steals", "8,16,24", "steals after these completed item counts (empty disables for new auctions)")
	reportPath := flag.String("report", "", "rebuild CSV reports from this auction log and exit")
	flag.Parse()
	if !slices.Contains([]string{"off", "minimal", "low", "medium", "high"}, o.thinking) {
		log.Fatal("-thinking is off, minimal, low, medium or high")
	}
	if *reportPath != "" {
		if err := report.Rebuild(*reportPath); err != nil {
			log.Fatal(err)
		}
		return
	}
	var err error
	o.steals, err = auction.ParseSteals(*schedule)
	if err != nil {
		log.Fatal(err)
	}
	if err := run(o); err != nil {
		log.Fatal(err)
	}
}

func run(o options) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Listen first: a taken port must not leave a new log behind.
	published, err := server.ParsePublished(o.published)
	if err != nil {
		return fmt.Errorf("-published: %w", err)
	}
	ln, err := listen(o.addr, o.phone || len(published) > 0)
	if err != nil {
		return err
	}
	defer ln.Close()
	// Behind a published port nobody is "this computer", so Pi gets a door of its
	// own that only programs inside the container can reach.
	inside := ln
	if len(published) > 0 {
		if inside, err = listen("127.0.0.1:0", false); err != nil {
			return err
		}
		defer inside.Close()
	}

	if o.fresh {
		// A list that does not load must not cost us the current auction.
		if _, err := loadSetup(o); err != nil {
			return err
		}
		backup, err := eventlog.Archive(o.log, time.Now(), report.Paths(o.log)...)
		if err != nil {
			return err
		}
		if backup != "" {
			fmt.Printf("The old auction is kept in %s\n", backup)
		}
	}

	events, history, err := eventlog.Open[auction.Event](o.log)
	if err != nil {
		return err
	}
	defer events.Close()

	var setup server.Setup
	if len(history) == 0 {
		if setup, err = loadSetup(o); err != nil {
			return err
		}
	}
	if setup.Voice, err = speaker(o); err != nil {
		return err
	}
	recorder := report.New(o.log, events, history)
	defer recorder.Close()
	a, err := server.New(recorder, history, setup, func() int64 { return time.Now().UnixMilli() })
	if err != nil {
		return fmt.Errorf("%s: %w", o.log, err)
	}
	var key server.HostKey
	if o.phone || len(published) > 0 {
		if key, err = server.LoadHostKey(filepath.Join(filepath.Dir(o.log), "host.key")); err != nil {
			return err
		}
	}
	if err := a.EnableMic(o.sttURL, o.containerHost); err != nil {
		return err
	}
	a.EnableVoice(ctx, o.voice)
	a.EnableBanter(ctx, o.model)
	port := ln.Addr().(*net.TCPAddr).Port
	if o.pi && o.model.URL != "" {
		log, err := startPedro(ctx, a, o, inside.Addr().(*net.TCPAddr).Port)
		if err != nil { // never a reason to stop the auction
			fmt.Fprintln(os.Stderr, "Pedro is off:", err)
		} else {
			defer log.Close()
		}
	}
	static, err := fs.Sub(web.Static, "static")
	if err != nil {
		return err
	}

	if len(history) == 0 {
		fmt.Printf("NEW auction, saved to %s\n", o.log)
	} else {
		fmt.Printf("RESUMED auction from %s (%d events)\n", o.log, len(history))
	}
	if len(published) > 0 {
		printPublishedLinks(os.Stdout, key, published)
	} else {
		fmt.Printf("  Host: http://127.0.0.1:%d/host\n  TV:   http://127.0.0.1:%d/room\n", port, port)
	}
	if o.phone && len(published) == 0 {
		printPhoneLinks(os.Stdout, key, networkAddrs(uint16(port)))
	}

	go a.Run(ctx.Done(), tickInterval, func(err error) { log.Print(err) })
	srv := &http.Server{
		Handler:           server.Handler(a, static, server.Access{Key: key, Published: published}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// Ending ctx ends the event streams, so Shutdown does not wait for them.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	if inside != ln {
		door := &http.Server{Handler: server.Handler(a, static, server.Access{}), ReadHeaderTimeout: srv.ReadHeaderTimeout, BaseContext: srv.BaseContext}
		go door.Serve(inside)
		defer door.Close()
	}
	go func() {
		<-ctx.Done()
		wait, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		srv.Shutdown(wait)
	}()
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// loadSetup reads the lists a new auction starts with.
func loadSetup(o options) (server.Setup, error) {
	setup := server.Setup{Steals: o.steals}
	var err error
	if setup.Players, err = loadPlayers(o.players); err != nil {
		return setup, err
	}
	setup.Prizes, err = loadPrizes(o.prizes)
	return setup, err
}

func loadPlayers(path string) ([]auction.Guest, error) {
	guests, err := auction.LoadGuestsFile(path)
	if err != nil {
		return nil, err
	}
	if err := server.CheckNames(guests); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return guests, nil
}

// speaker makes new clips with the speech server, which has the model loaded, or
// with llama-tts, which loads it for every clip. Without either Pedro is silent and
// there are no jokes.
func speaker(o options) (voice.Generator, error) {
	if o.sttURL == "" {
		if voice.Installed() {
			return voice.LlamaTTS{}, nil
		}
		return nil, nil
	}
	url, err := speech.SpeechURL(o.sttURL, o.containerHost)
	return voice.SpeechServer{URL: url}, err
}

func loadPrizes(path string) ([]auction.Prize, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	prizes, err := auction.LoadPrizes(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return prizes, nil
}
