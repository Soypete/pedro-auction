package banter

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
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
	Numbers  []int    // the amounts and item numbers of this moment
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
	deed     = regexp.MustCompile(`^([A-Z][A-Za-z']*) (takes?|leads?|bids?|has|gets?|got|grabs?|snags?|says?|wants?|owns?|is (in|leading|ahead|winning))\b`)
	subjects = set("who it this that what everyone everybody somebody someone anybody anyone candy we you i here there no any more all those these the bidding bids")
	sizes    = set("big bigger biggest small smaller smallest tiny little huge giant large tall short mini")
	allowed  = set("i im ill ive id pedro tv wow")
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
	if clockCall.MatchString(strings.ReplaceAll(low, "'", "")) || !f.Sold && resultCall.MatchString(low) || f.HasBid && noBids.MatchString(low) {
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

// names finds people. Only the players of this moment may be named, and a
// capital inside a sentence that is no player and not in the item's own words is
// taken for a person nobody knows.
func (f Facts) names(line string, public map[string]bool) error {
	known := func(list []string, w string) bool {
		return slices.ContainsFunc(list, func(name string) bool { return strings.EqualFold(name, w) })
	}
	opening := true // the next word starts a sentence
	before := ""
	for _, field := range strings.Fields(line) {
		word := strings.TrimFunc(field, func(r rune) bool { return !unicode.IsLetter(r) })
		bare := strings.TrimSuffix(word, "'s")
		if bare != "" && unicode.IsUpper([]rune(bare)[0]) {
			low := strings.Join(tokens(bare), "")
			shout := len(bare) > 1 && bare == strings.ToUpper(bare)
			switch {
			case known(f.Players, bare):
				if !known(f.Names, bare) {
					return ErrName
				}
				if sizes[before] {
					return ErrUnkind // "little Ben"
				}
			case opening, shout, public[low], allowed[low]:
			default:
				return ErrName
			}
		}
		if word != "" {
			before = strings.ToLower(word)
		}
		opening = strings.ContainsAny(field[len(field)-1:], ".!?:")
	}
	for _, sentence := range regexp.MustCompile(`[.!?:]+\s*`).Split(line, -1) {
		if m := deed.FindStringSubmatch(sentence); m != nil {
			who := strings.TrimSuffix(m[1], "'s")
			if low := strings.ToLower(who); !known(f.Names, who) && !subjects[low] && !public[low] {
				return ErrName
			}
		}
	}
	return nil
}

var numberWord = func() map[string]int {
	m := map[string]int{"hundred": 100, "thousand": 1000, "million": 1000000}
	for i, w := range strings.Fields("zero one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen") {
		m[w] = i
	}
	for i, w := range strings.Fields("twenty thirty forty fifty sixty seventy eighty ninety") {
		m[w] = 20 + 10*i
	}
	return m
}()

var numberPart = regexp.MustCompile(`\d[\d,.]*\d|\d|[a-z]+`)

// numbers reads the amounts in lower case text, as digits or words.
func numbers(low string) []int {
	var found []int
	value, last := 0, 0 // last is the size of the previous number word; 0 is none
	flush := func() {
		if last != 0 {
			found = append(found, value)
		}
		value, last = 0, 0
	}
	parts := numberPart.FindAllString(low, -1)
	for i, w := range parts {
		if w[0] >= '0' && w[0] <= '9' {
			flush()
			n, err := strconv.Atoi(strings.ReplaceAll(w, ",", ""))
			if err != nil {
				n = -1 // 4.50 and the like never fit
			}
			found = append(found, n)
			continue
		}
		n, ok := numberWord[w]
		switch {
		case !ok:
			if !(w == "and" && last == 100) {
				flush()
			}
		case n == 1 && last == 0 && (i+1 == len(parts) || !slices.Contains([]string{"dollar", "hundred", "thousand", "million", "buck"}, parts[i+1])):
			// "this one", "who wants one"
		case n >= 100:
			value, last = max(value, 1)*n, 100
		case last == 0 || last == 100 || last >= 20 && n < 10 && n > 0:
			value += n
			last = max(n, 1)
		default:
			flush()
			value, last = n, max(n, 1)
		}
	}
	flush()
	return found
}

func (f Facts) numbersFit(low string) bool {
	fits := append(numbers(strings.ToLower(f.Public)), f.Numbers...)
	for _, n := range numbers(low) {
		if !slices.Contains(fits, n) {
			return false
		}
	}
	return true
}
