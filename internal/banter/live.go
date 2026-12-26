package banter

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Facts is what a live auctioneer line may talk about: the app hands them to the
// model for one moment and then holds the line to them.
type Facts struct {
	Public   string   // the item's name and clue
	Secrets  []string // contents of wrapped items that are not sold
	Players  []string // everybody
	Names    []string // the players this moment is about
	Items    []string // the names of all items
	Lot      int      // the item's number
	Amount   int      // the leading bid, the price that was paid, or a payout
	Ask      int      // the next bid, which nobody has made yet
	Sold     bool     // somebody just won something
	Payout   bool     // the pot is being paid out
	HasBid   bool
	MostWord int
}

// Why a line is not spoken. The reasons go into the decision log.
var (
	ErrUnreadable = errors.New("not readable aloud")
	ErrLong       = errors.New("too long")
	ErrName       = errors.New("a name that does not fit")
	ErrNumber     = errors.New("a number that does not fit")
	ErrClaim      = errors.New("something only the app may call")
	ErrSecret     = errors.New("a surprise")
	ErrUnkind     = errors.New("not for this party")
)

var (
	// The clock is the app's, and so is every result.
	clockCall   = regexp.MustCompile(`\bgoing,? (going|gone|once|twice)\b|\b(last|final) (call|chance|bid)\b|\b(closed|closing|paused|unsold|time is up|times up)\b`)
	resultCall  = regexp.MustCompile(`\b(sold|won|wins?|winners?|winning)\b|\b(goes|went|going) (home )?(to|with)\b|\btakes? (it|this|that|home)\b`)
	noBids      = regexp.MustCompile(`\b(no|zero|any) bids?\b|\bno (one|takers)\b|\bnobody\b|\bfirst bid\b`)
	promise     = regexp.MustCompile(`\b(free|discount|refund|bargain|half|double|triple|for nothing)\b`)
	moneyMove   = regexp.MustCompile(`\b(pays?|paid|payout|pot|change|bank|cash|money|balance|wallet)\b`)
	everySingle = regexp.MustCompile(`(?i)\bevery single\b`)
	// Nobody told the app who is a he and who is a she.
	gendered = regexp.MustCompile(`\b(he|she|him|her|his|hers|himself|herself|sir|madam|gentleman|lady|boy|girl)\b`)
	deed     = regexp.MustCompile(`([a-z']+) (?:takes|took|leads|led|bids|has|gets|got|grabs|grabbed|snags|snagged|says|wants|owns|wins|won|steals|stole|bought|buys|is (?:in|leading|ahead|winning|out))\b`)
	givenTo  = regexp.MustCompile(`\b(?:sold|goes|went|going|home|off|belongs|congratulations|congrats) to ([a-z']+)`)
	trailing = regexp.MustCompile(`\b(losing|lost|lose|loses|outbid|behind|gives up|gave up|(drops|dropped|is) out)\b`)
	subjects = set("who it this that what everyone everybody somebody someone anybody anyone candy we you i here there no any more all those these the one bidding bids")
	receiver = set("a an the you all everyone everybody somebody someone our this that one its")
	// These names are also helping verbs: "who will" is about nobody called Will.
	helpers = set("will may")
	helped  = set("who it this that what everyone everybody somebody someone anybody anyone we you i they these those there which nobody")
	sizes   = set("big bigger biggest small smaller smallest tiny little huge giant large tall short mini")
	allowed = set("i im ill ive id pedro tv wow")
)

// fine words are banned from the jokes for a reason that Facts checks here instead.
var fine = set(`
zero one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen
seventeen eighteen nineteen twenty thirty forty fifty sixty seventy eighty ninety hundred first
sold winner winners winning won wins win bid bids bidding bidder bidders goingonce goingtwice lastcall bidis
big bigger biggest small smaller smallest tiny little huge giant large tall short size
money cash dollar dollars bucks pot payout change bank pay pays paid nobody price
hot double triple half pound pounds
`)

// Tidy turns model text into plain words for the voice: no emoji, no markup.
func Tidy(line string) string {
	line = strings.NewReplacer("<think>", "", "</think>", "", "’", "'", "‘", "'", "—", ", ", "–", ", ", " - ", ", ", "…", "...", "&", " and ").Replace(line)
	line = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSpace(r) || strings.ContainsRune(".,!?'-$:;%#", r) {
			return r
		}
		return -1
	}, line)
	line = strings.Join(strings.Fields(line), " ")
	return strings.TrimSpace(strings.ReplaceAll(line, " ,", ","))
}

// Check says why a tidy line may not be spoken, or nil. It never echoes the line.
func (f Facts) Check(line string) error {
	words := tokens(line)
	if len(words) == 0 {
		return ErrUnreadable
	}
	for _, r := range strings.Map(fold, line) {
		if unicode.IsLetter(r) && (r < 'a' || r > 'z') || strings.ContainsRune("%#", r) {
			return ErrUnreadable
		}
	}
	if len(words) > f.MostWord || len(line) > 240 {
		return ErrLong
	}
	public := set(strings.Join(tokens(f.Public), " "))
	if f.secret(words, public) {
		return ErrSecret
	}
	if err := f.names(line, public); err != nil {
		return err
	}
	low := strings.ToLower(line)
	words = tokens(everySingle.ReplaceAllString(line, "every")) // the bare word is about people
	if clockCall.MatchString(strings.ReplaceAll(low, "'", "")) || !f.Sold && resultCall.MatchString(low) || f.HasBid && (noBids.MatchString(low) || trailing.MatchString(low)) {
		return ErrClaim
	}
	if !f.numbersFit(low) || promise.MatchString(low) && !public["double"] && !public["half"] && !public["triple"] && !public["free"] {
		return ErrNumber
	}
	if gendered.MatchString(low) || !f.Payout && moneyMove.MatchString(low) {
		return ErrUnkind
	}
	for i := range words {
		var span string
		for _, w := range words[i:] {
			span += w
			if (forbidden[span] || relative(span)) && !fine[span] && !public[span] {
				return ErrUnkind
			}
		}
	}
	return nil
}

func (f Facts) secret(words []string, public map[string]bool) bool {
	private := map[string]bool{}
	for _, secret := range f.Secrets {
		for _, w := range tokens(secret) {
			if len(w) >= 3 && !filler[w] && !public[w] {
				private[strings.TrimSuffix(w, "s")] = true
			}
		}
	}
	return slices.ContainsFunc(words, func(w string) bool { return private[strings.TrimSuffix(w, "s")] })
}

// names finds people. Only the players of this moment may be named, in capitals or
// not. A capital inside a sentence that is no player and not in the item's own
// words, or whoever does something here, is taken for a person nobody knows.
func (f Facts) names(line string, public map[string]bool) error {
	opening := true // the next word starts a sentence
	before := ""
	for _, field := range strings.Fields(line) {
		for i, word := range strings.FieldsFunc(strings.ReplaceAll(field, "'s", ""), func(r rune) bool { return !unicode.IsLetter(r) }) {
			low := strings.Map(fold, word)
			upper := unicode.IsUpper([]rune(word)[0])
			shout := len(word) > 1 && word == strings.ToUpper(word)
			switch {
			case named(f.Players, low):
				if !upper && helpers[low] && helped[before] {
					break
				}
				if !named(f.Names, low) {
					return ErrName
				}
				if sizes[before] {
					return ErrUnkind // "little Ben"
				}
			case !upper, opening && i == 0, shout, public[low], allowed[low]:
			default:
				return ErrName
			}
			before = low
		}
		opening = strings.ContainsAny(field[len(field)-1:], ".!?:")
	}
	low := strings.ToLower(line)
	for _, m := range append(deed.FindAllStringSubmatch(low, -1), givenTo.FindAllStringSubmatch(low, -1)...) {
		if who := strings.TrimSuffix(m[1], "'s"); !named(f.Names, who) && !subjects[who] && !receiver[who] && !public[who] {
			return ErrName
		}
	}
	// Another item's name is as wrong as another person's.
	for _, item := range f.Items {
		if item = strings.ToLower(item); len(tokens(item)) > 1 && strings.Contains(low, item) && !strings.Contains(strings.ToLower(f.Public), item) {
			return ErrName
		}
	}
	return nil
}

// mentioned lists the players in a text. "Who will" is not about Will.
func mentioned(text string, players []string) []string {
	var found []string
	words := tokens(text)
	for _, p := range players {
		if slices.ContainsFunc(words, func(w string) bool { return named([]string{p}, w) }) && !onlyHelps(words, p) {
			found = append(found, p)
		}
	}
	return found
}

func onlyHelps(words []string, name string) bool {
	for i, w := range words {
		if named([]string{name}, w) && !(helpers[w] && i > 0 && helped[words[i-1]]) {
			return false
		}
	}
	return true
}

// named finds a name in a list, whatever the letters' case, and with a plain "s".
func named(list []string, word string) bool {
	return slices.ContainsFunc(list, func(name string) bool {
		name = strings.Map(fold, name)
		return word == name || word == name+"s"
	})
}

var (
	sentenceMark = regexp.MustCompile(`[,;:.!?]+(\s+|$)`)
	inDollars    = regexp.MustCompile(`\$|\b(dollars?|bucks?)\b`)
	asking       = regexp.MustCompile(`\b(who|whos|next|anyone|anybody|hear|looking|need|want|give|go to|make it|can i|lets)\b|\?`)
	firstBid     = regexp.MustCompile(`\b(first|starts?|starting|opens?|opening|begins?)\b`)
	beating      = regexp.MustCompile(`\b(beats?|tops?|over|above|than|past)\b`)
)

// numbersFit holds every number to what it is said to be: the item's number, the
// amount that was bid or paid, or the price that is still asked for.
func (f Facts) numbersFit(low string) bool {
	own := numbers(strings.ToLower(f.Public))
	for start := 0; start < len(low); {
		end := len(low)
		if at := sentenceMark.FindStringIndex(low[start:]); at != nil {
			end = start + at[1]
		}
		clause := strings.ReplaceAll(low[start:end], "'", "")
		start = end
		lots, amounts := lotsAndAmounts(clause)
		for _, n := range lots {
			if n != f.Lot && !slices.Contains(own, n) {
				return false
			}
		}
		someone := len(mentioned(clause, f.Players)) > 0
		asks := asking.MatchString(clause) || f.Amount == 0 && firstBid.MatchString(clause)
		for _, n := range amounts {
			switch {
			case slices.Contains(own, n) && n != f.Amount && n != f.Ask && !inDollars.MatchString(clause):
			case n != 0 && n == f.Amount && (f.Ask == 0 || !asks || beating.MatchString(clause)):
			case n != 0 && n == f.Ask && asks && !someone && !beating.MatchString(clause):
			default:
				return false
			}
		}
	}
	return true
}
