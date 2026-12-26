package server

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/banter"
	"github.com/Soypete/pedro-auction/internal/voice"
)

const (
	quietMS      = 2500  // since the last event or optional clip
	speechLifeMS = 20000 // an answer nobody could say by then stays on the phone
	countdownMS  = 9000  // room for a short line before the last five seconds
)

// speech is Pedro's answer on its way to the TV. It has the lowest priority.
type speech struct {
	url     string
	line    string
	untilMS int64
	seq     int // the event the last answers were spoken after, and how many
	said    int
	version int
}

func (s *speech) drop() { s.url = ""; s.version++ }

// unkind finds talk about age, about who has little money and about who has not
// won. Such an answer is shown on the phone and never spoken, and neither is any
// answer to such a question.
var unkind = regexp.MustCompile(`(?i)\b(broke|poor|poorest|rich|richest|balances?|afford|empty|loser|lost|losing|victim|nothing|nobody|old|older|oldest|young|younger|youngest|age|aged|years?)\b` +
	`|\bno (money|cash|prizes?|items?)\b|\b(only|just) (has|have)\b|\bhas(n't| not| only| just)\b|\bhave(n't| not)\b|\bdid(n't| not) (win|get)\b|\b(not|never) won\b|\beveryone else\b|\bstill waiting\b|\bwithout an?\b|\bout of (money|cash)\b|\bhas \$?\d|\bleft\b|\bshort\b`)

// claim finds an answer that says something was just done. When Pi has done
// nothing, such an answer is false and is not shown.
var claim = regexp.MustCompile(`(?i)^(sold|done|okay, done|undone|paused|resumed|skipped|muted|unmuted|started)\b|\bsold!|\bgoing (once|twice)\b|\bgoes to\b` +
	`|\bi('ve| have|'ll| will)? (just )?(sold|started|start|paused|pause|placed|place|put|undone|undid|undo|skipped|skip|muted|mute|paid|pay|gave|given|give)\b` +
	`|\b(bid|bids|clock|sound|tv|jokes?|item|lot|steal|pot|payout) (is|are|has been|have been) (now )?(placed|in|paused|running|started|open|live|muted|off|on|skipped|undone|sold|paid|settled)\b|\btap yes\b`)

func speakable(line string) bool {
	return len(line) <= 160 && !unkind.MatchString(strings.ReplaceAll(line, "’", "'"))
}

// tellsSecret looks for the contents of a wrapped item that is not sold. Pi never
// sees them, so this only stops a lucky guess.
func (a *Auction) tellsSecret(line string) bool {
	line = strings.ToLower(line)
	return slices.ContainsFunc(a.unsoldSecrets(), func(secret string) bool {
		secret = strings.ToLower(strings.TrimSpace(secret))
		return secret != "" && strings.Contains(line, secret)
	})
}

// unsoldSecrets lists what is in the wrapped items that are not sold yet.
func (a *Auction) unsoldSecrets() []string {
	sold := map[int]bool{}
	for _, w := range a.state.Winners {
		sold[w.Lot] = true
	}
	var secrets []string
	for _, p := range a.state.Prizes {
		if p.Wrapped && !sold[p.Lot] {
			secrets = append(secrets, p.SecretContents)
		}
	}
	return secrets
}

func (a *Auction) itemNames() []string {
	var names []string
	for _, p := range a.state.Prizes {
		names = append(names, p.Name)
	}
	return names
}

// ledger is the public side of the state, to check an answer against.
func (a *Auction) ledger() banter.Ledger {
	s := &a.state
	l := banter.Ledger{Players: a.playerNames(), Items: a.itemNames(), Lot: s.CurrentLot, Bid: s.HighBid, Pot: s.Pot}
	for _, p := range s.Prizes {
		if p.Lot == s.CurrentLot {
			l.Item = p.Name
		}
	}
	if s.HighBidder != "" {
		l.Leader = a.playerName(s.HighBidder)
	}
	if s.Phase == auction.PhaseBidding || s.Phase == auction.PhaseGoingOnce || s.Phase == auction.PhaseGoingTwice {
		l.Ask, l.Least = a.asked(), auction.HostView(*s, a.now()).MinBid
	}
	if s.Payout != nil {
		l.Payout = s.Payout.PerPerson
	}
	for _, w := range s.Winners {
		price := w.Price
		if w.StolenFrom != "" {
			price = w.StolenFor
		}
		l.Sales = append(l.Sales, banter.Sale{Lot: w.Lot, Item: w.Name, Player: a.playerName(w.Player), Price: price})
	}
	return l
}

// prepareSpeech makes the clip in the background. The caller holds mu.
func (a *Auction) prepareSpeech(line string) {
	if a.voiceDir == "" || a.state.Muted {
		return
	}
	cache := voice.Cache{Dir: a.voiceDir, Generator: a.tts}
	version := a.pedro.speech.version
	go func() {
		l := voice.Line{Text: line}
		if _, err := cache.Ensure(l); err != nil {
			return // the phone has the answer
		}
		path, ok := cache.Path(l)
		if !ok {
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if s := &a.pedro.speech; s.version == version {
			s.line = line
			s.url, s.untilMS = "/audio/"+filepath.Base(path), a.now()+speechLifeMS
		}
	}()
}

// trySpeech plays a ready answer in a quiet moment. It goes out in the group of
// the jokes, which every call, bid and countdown cuts off.
func (a *Auction) trySpeech(now int64) {
	p, s := &a.pedro.speech, &a.state
	if p.url == "" {
		return
	}
	if now > p.untilMS || s.Muted || a.ledger().Check(p.line) != nil { // it may have been true when he said it
		p.drop()
		return
	}
	if s.Seq != p.seq {
		p.seq, p.said = s.Seq, 0
	}
	// Slot 6 comes after the jokes and before the countdown. Outside bidding there
	// is no countdown, so later answers may use the slots after it.
	last := 6
	live := s.Phase == auction.PhaseBidding || s.Phase == auction.PhaseGoingOnce || s.Phase == auction.PhaseGoingTwice
	if !live {
		last = 15
	}
	if 6+p.said > last || now-max(s.TimeMS, a.live.last) < quietMS ||
		(live && !s.Paused && (s.Phase != auction.PhaseBidding || s.DeadlineMS-now < countdownMS)) {
		return
	}
	a.timed("banter", p.url, 6+p.said)
	p.said++
	a.live.last = now
	p.drop()
}
