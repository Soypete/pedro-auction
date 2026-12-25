// Package banter prepares optional, public-only auction color commentary.
package banter

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

var rejected = errors.New("unsafe or invalid banter")

// Fold common Latin accents without dependencies. Reject unfamiliar scripts
// in generated lines rather than allowing lookalikes through the gate.
func fold(r rune) rune {
	r = unicode.ToLower(r)
	if r < 128 {
		return r
	}
	for _, group := range []string{"aàáâãäåāăąǎ", "cçćĉċč", "dďđ", "eèéêëēĕėęě", "gĝğġģ", "hĥħ", "iìíîïĩīĭįı", "jĵ", "kķ", "lĺļľł", "nñńņň", "oòóôõöøōŏő", "rŕŗř", "sśŝşšſ", "tţťŧ", "uùúûüũūŭůűų", "wŵ", "yýÿŷ", "zźżž"} {
		if strings.ContainsRune(group, r) {
			return rune(group[0])
		}
	}
	if unicode.IsMark(r) {
		return -1
	}
	return r
}

func tokens(s string) []string {
	return strings.FieldsFunc(strings.Map(fold, s), func(r rune) bool { return !unicode.IsLetter(r) })
}

func set(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

var forbidden = set(`
zero one two three four five six seven eight nine ten eleven
twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty thirty forty fifty
sixty seventy eighty ninety hundred thousand million billion trillion dozen pair double
triple half quarter first second third fourth fifth sixth seventh eighth ninth
tenth once twice thrice quadrillion zillion dozens score single quadruple halves quarters
eleventh twelfth thirteenth fourteenth fifteenth sixteenth seventeenth eighteenth nineteenth twentieth thirtieth fortieth
fiftieth sixtieth seventieth eightieth ninetieth hundredth thousandth
sold winner winners winning won wins win bid bids bidding bidder bidders
goingonce goingtwice lastcall bidis
age aged ages old older oldest elderly ancient grownup toddler
teen teenager teenage youngest youthful kiddo senior junior middleaged young younger baby
babies infant boomer years
size weight fat fatty skinny thin short tall huge tiny small big
large giant heavy heavier chubby obese slim ugly fatso shorty tubby gigantic
enormous massive minuscule little smaller bigger biggest largest smallest tallest shortest lighter
overweight pounds height
money cash dollar dollars bucks buck cents cent coins coin price cost
pay paid payment bank wallet pot payout change balance broke bankrupt poor
rich wealthy cheap expensive afford debt penniless empty nothing none nobody loser
losers lose lost prizeless emptyhanded without zilch nada credit debit currency dime
nickel penny pennies paying costs costly poorer richer richest poorest cheaper cheapest
earnings salary millionaire billionaires refund buy buying sell selling prizefree leftout
dumb stupid idiot idiots moron fool foolish sillyhead lame bad hate nasty
mean rude stink stinks sucks suck shutup shut kill die dead death
crazy gross smelly pathetic worthless weird freak nerd cry crybaby
adult sexy sex naked nude kiss hot drunk beer wine booze alcohol
drugs weed smoke damn hell crap ass butt bitch bastard shit fuck
dick piss porn poop fart whiskey smoking cigar cigarettes cocaine gun knife
murder punch fight violence blood bloody boobs pussy asshole bullshit shitty fucking
stupidest suckers sucker jerk dummy dork boring stinky lazy trash garbage disgusting
hated hates useless clueless dumbest fools
`)

var filler = set("a an the of and or in with for to by pack bag box bars bar candy candies")

// privateWords removes only disclosures already made for this lot.
func privateWords(s PublicState, secrets []string) []string {
	public := set(strings.Join(tokens(s.LotName+" "+s.Clue), " "))
	var out []string
	for _, secret := range secrets {
		for _, w := range tokens(secret) {
			if !public[w] {
				out = append(out, w)
			}
		}
	}
	return out
}

// relative says whether a word names somebody's grandparent or grandchild, which
// talks about age. "Grand" alone is fine.
func relative(w string) bool { return len(w) > len("grand") && strings.HasPrefix(w, "grand") }

// Check takes still-private contents. It never echoes rejected input.
func Check(line string, unsoldSecrets, playerNames []string) error {
	if len(line) > 480 || utf8.RuneCountInString(line) > 120 || len(strings.Fields(line)) > 18 {
		return rejected
	}
	for _, r := range strings.Map(fold, line) {
		if !(r >= 'a' && r <= 'z' || strings.ContainsRune(" .,!?'-", r)) {
			return rejected
		}
	}
	words := tokens(line)
	if len(words) == 0 || len(words) > 18 {
		return rejected
	}
	blocked := map[string]bool{}
	for _, name := range playerNames {
		for _, w := range tokens(name) {
			blocked[w] = true
		}
	}
	for _, secret := range unsoldSecrets {
		for _, w := range tokens(secret) {
			if len(w) >= 2 && !filler[w] {
				blocked[w] = true
				// A singular call can disclose a plural label and vice versa.
				if len(w) > 3 && strings.HasSuffix(w, "s") {
					blocked[strings.TrimSuffix(w, "s")] = true
				} else {
					blocked[w+"s"] = true
				}
			}
		}
	}
	// Check contiguous spans to catch splits like S.O.L.D. and No-ra.
	for i := range words {
		var span string
		for _, w := range words[i:] {
			span += w
			if forbidden[span] || blocked[span] || relative(span) {
				return rejected
			}
		}
	}
	return nil
}
