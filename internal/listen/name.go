package listen

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Soypete/pedro-auction/internal/auction"
)

// Roster knows who is in the room and how speech-to-text may write their names.
// A word that could be two people gives both, so the phone asks the host.
type Roster struct {
	ids       []string            // in seating order
	spellings map[string][]string // everybody who may be meant by a word
}

// maxChoices is how many players the host is asked to choose from.
const maxChoices = 3

// NewRoster refuses a name or a spelling that already means something else to
// the microphone, such as "hundred", "next" or anything close to "Pedro".
func NewRoster(players []auction.Player) (*Roster, error) {
	r := &Roster{spellings: map[string][]string{}}
	for _, p := range players {
		r.ids = append(r.ids, p.ID)
		for _, w := range append([]string{p.ID}, p.SoundsLike...) {
			if use := taken(w); use != "" {
				return nil, fmt.Errorf("%s: %q cannot stand for a player, because %s", p.Name, w, use)
			}
			if !slices.Contains(r.spellings[w], p.ID) {
				if len(r.spellings[w]) == maxChoices {
					return nil, fmt.Errorf("%s: %q already stands for %d players, the most the phone can offer", p.Name, w, maxChoices)
				}
				r.spellings[w] = append(r.spellings[w], p.ID)
			}
		}
	}
	return r, nil
}

// taken says what else a word means here, or "".
func taken(w string) string {
	if filler(w) {
		return "it can be part of a bid"
	}
	if start, hint := Start(w, 0, true); start || hint {
		return "it starts an item"
	}
	for wake := range wakeWords {
		if edits(w, wake) <= 1 {
			return "it is too close to Pedro's name"
		}
	}
	return ""
}

// Names accepts a short name call, possibly with fillers and an amount.
// Only the host's asked price is used. One unexpected word vetoes the call.
func (r *Roster) Names(text string) []string {
	text = strings.ReplaceAll(strings.ToLower(text), "’", "'")
	words := strings.FieldsFunc(text, func(c rune) bool { return unicode.IsSpace(c) || strings.ContainsRune(",.!?—-", c) })
	if len(words) > 6 {
		return nil
	}
	var ids []string
	for _, w := range words {
		if filler(w) {
			continue
		}
		matches := r.match(w)
		if len(matches) == 0 {
			return nil
		}
		for _, id := range matches {
			if len(ids) < maxChoices && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

func filler(word string) bool {
	switch word {
	case "it's", "its", "i'm", "me", "for", "here", "bid", "dollar", "dollars", "please", "yes", "and", "hundred", "zero":
		return true
	}
	if _, ok := amounts[word]; ok {
		return true
	}
	_, err := strconv.ParseUint(strings.TrimPrefix(word, "$"), 10, 32)
	return err == nil
}

// match finds everybody a word may mean, the likeliest first.
func (r *Roster) match(w string) []string {
	if ids, ok := r.spellings[w]; ok {
		return ids
	}
	if len(w) < 4 || len(w) > 12 {
		return nil
	}
	for _, c := range w {
		if c < 'a' || c > 'z' {
			return nil
		}
	}
	// Restrict fuzzy matches to similar sounds. Plain edit distance alone
	// would turn common words such as "same" into a call for Ben.
	type candidate struct {
		id   string
		cost int
	}
	var choices []candidate
	key := sound(w)
	for _, id := range r.ids {
		if len(id) < 4 {
			continue
		}
		distance := edits(w, id)
		if distance > 2 {
			continue
		}
		// Preserve both close endings (e.g. Jos- could be Astrid or Silas).
		sameStem := len(w) == len(id) && w[:len(w)-1] == id[:len(id)-1]
		sameEdges := len(id) >= 5 && w[0] == id[0] && w[len(w)-1] == id[len(id)-1]
		if key != sound(id) && (distance != 1 || !(sameStem || sameEdges)) {
			continue
		}
		cost := distance * 2
		if w[len(w)-1] != id[len(id)-1] {
			cost++
		}
		choices = append(choices, candidate{id, cost})
	}
	slices.SortStableFunc(choices, func(a, b candidate) int { return a.cost - b.cost })
	var ids []string
	for _, c := range choices {
		if c.cost > choices[0].cost+1 {
			break
		}
		ids = append(ids, c.id)
	}
	if len(ids) > 0 {
		ids = append(ids, r.rivals(w, ids)...)
	}
	return ids
}

// rivals finds players as likely as the best match, so a common word becomes a
// question on the phone and never a guess: "lake" is one letter from Jasper
// although it sounds more like Juno.
func (r *Roster) rivals(w string, ids []string) []string {
	best := edits(w, ids[0])
	var more []string
	for _, id := range r.ids {
		if len(id) < 4 || slices.Contains(ids, id) {
			continue
		}
		sameSound := best > 1 && sound(w) == sound(id)
		sameEdge := w[:2] == id[:2] || w[len(w)-2:] == id[len(id)-2:]
		if sameSound || len(w) == 4 && edits(w, id) <= best && sameEdge {
			more = append(more, id)
		}
	}
	return more
}

// Levenshtein distance for short ASCII roster names.
func edits(a, b string) int {
	var row [13]int
	for j := 0; j <= len(b); j++ {
		row[j] = j
	}
	for i := range a {
		diag := row[0]
		row[0] = i + 1
		for j := range b {
			cost := diag
			if a[i] != b[j] {
				cost++
			}
			diag = row[j+1]
			row[j+1] = min(cost, row[j]+1, diag+1)
		}
	}
	return row[len(b)]
}

// Keep consonants and vowel positions. Allow vowel changes only on longer
// calls, preserving the distinctions between short names like Ben and Gus.
func sound(w string) string {
	w = strings.NewReplacer("ph", "f", "ck", "k", "c", "k", "y", "i").Replace(w)
	var key []rune
	for _, r := range w {
		if strings.ContainsRune("aeiou", r) {
			r = '*'
		}
		if len(key) == 0 || key[len(key)-1] != r {
			key = append(key, r)
		}
	}
	return string(key)
}
