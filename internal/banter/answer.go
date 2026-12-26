package banter

import (
	"errors"
	"regexp"
	"slices"
	"strings"
)

// Ledger is what everybody may know about the auction now. An answer to a question
// is held to it before it is spoken.
type Ledger struct {
	Players     []string
	Items       []string
	Lot         int    // the item on the block, or 0
	Item        string // its name
	Leader      string
	Bid         int
	Ask, Least  int // the asked price, and the lowest bid the rules take
	Pot, Payout int
	Sales       []Sale
}

type Sale struct {
	Lot    int
	Item   string
	Player string
	Price  int
}

// ErrUnproved means that the state does not show a line to be true.
var ErrUnproved = errors.New("not shown by the state")

var (
	leads   = regexp.MustCompile(`\b(leads?|leading|ahead|winning|high(est)?|top bid(der)?|bids?|bidding)\b`)
	won     = regexp.MustCompile(`\b(won|wins|got|gets|bought|took|has|owns|went to|stole|sold)\b`)
	potWord = regexp.MustCompile(`\bpot\b`)
	payWord = regexp.MustCompile(`\b(payout|pays?|each|everyone|everybody|every player)\b`)
	askWord = regexp.MustCompile(`\b(next bid|minimum|at least|lowest|asking|asked)\b`)
	least   = regexp.MustCompile(`\b(minimum|at least|lowest)\b`)
	negated = regexp.MustCompile(`\b(not|never|no|nobody|none|neither|nor)\b|n't\b`)
	state   = regexp.MustCompile(`\b(paused|running|open|closed|over|started|muted|steal|stole)\b`)
	ending  = regexp.MustCompile(`[.!?]+(\s+|$)`)
)

// Check passes a line only when each sentence claims nothing, or says one thing that
// the state shows: who leads, who won what for how much, the pot, a payout, the next
// bid or the item on the block.
func (l Ledger) Check(line string) error {
	low := strings.ToLower(strings.ReplaceAll(line, "’", "'"))
	low = regexp.MustCompile(`\bno\. `).ReplaceAllString(low, "no ") // "Bag No. 2"
	for low != "" {
		end := len(low)
		if at := ending.FindStringIndex(low); at != nil {
			end = at[1]
		}
		if !l.shows(low[:end]) {
			return ErrUnproved
		}
		low = low[end:]
	}
	return nil
}

func (l Ledger) shows(sentence string) bool {
	var items []string
	rest := sentence
	longest := slices.Clone(l.Items)
	slices.SortFunc(longest, func(a, b string) int { return len(b) - len(a) })
	for _, item := range longest {
		plain := strings.ToLower(strings.ReplaceAll(item, "No. ", "No "))
		if plain != "" && strings.Contains(rest, plain) {
			items = append(items, item)
			rest = strings.ReplaceAll(rest, plain, " , ")
		}
	}
	players := mentioned(rest, l.Players)
	lots, amounts := lotsAndAmounts(rest)
	claims := func(kind *regexp.Regexp) bool { return kind.MatchString(rest) }
	if strings.Contains(rest, "?") {
		return len(lots)+len(amounts) == 0 && (len(players) == 0 || !claims(leads) && !claims(won))
	}
	if len(items)+len(players)+len(lots)+len(amounts) == 0 {
		return !claims(leads) && !claims(won) && !claims(potWord) && !claims(state)
	}
	if claims(negated) || claims(state) {
		return false
	}
	fits := func(item string, lot int, player string, amount int) bool {
		return !slices.ContainsFunc(items, func(i string) bool { return i != item }) &&
			!slices.ContainsFunc(lots, func(n int) bool { return n != lot }) &&
			!slices.ContainsFunc(players, func(p string) bool { return p != player || p == "" }) &&
			!slices.ContainsFunc(amounts, func(n int) bool { return n != amount || amount < 0 })
	}
	pot, pay, ask, lead, sale := claims(potWord), claims(payWord), claims(askWord), claims(leads), claims(won)
	switch {
	case pot && !pay:
		return !lead && !sale && fits("", 0, "", l.Pot)
	case pay:
		return !lead && !sale && l.Payout > 0 && fits("", 0, "", l.Payout)
	case ask:
		price := l.Ask
		if claims(least) {
			price = l.Least
		}
		return !sale && price > 0 && fits(l.Item, l.Lot, "", price)
	case lead && !sale:
		return l.Leader != "" && len(players) == 1 && fits(l.Item, l.Lot, l.Leader, l.Bid)
	case sale && !lead:
		// Without a name nothing says who; without an item or price only that.
		return len(players) == 1 && slices.ContainsFunc(l.Sales, func(s Sale) bool { return fits(s.Item, s.Lot, s.Player, s.Price) })
	}
	return !lead && !sale && l.Lot > 0 && len(players)+len(amounts) == 0 && fits(l.Item, l.Lot, "", -1)
}
