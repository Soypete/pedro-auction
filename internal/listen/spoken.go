package listen

import (
	"slices"
	"strings"
	"unicode"
)

// longestAmount is the most words one amount takes: "one hundred and twenty five".
const longestAmount = 5

// Spoken finds every player and dollar amount mentioned in a longer request. It
// is a check on what someone else understood, never a reason to act by itself.
func (r *Roster) Spoken(text string) (players []string, dollars []int) {
	words := strings.FieldsFunc(strings.ToLower(text), func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c) && !strings.ContainsRune("$'’", c)
	})
	for i, w := range words {
		w = strings.TrimSuffix(strings.ReplaceAll(w, "’", "'"), "'s")
		for _, id := range r.match(w) {
			if !slices.Contains(players, id) {
				players = append(players, id)
			}
		}
		words[i] = w
	}
	for i := 0; i < len(words); {
		used := 1
		for n := min(longestAmount, len(words)-i); n > 0; n-- {
			if v := parse(strings.Join(words[i:i+n], " ")); v > 0 {
				dollars = append(dollars, v)
				used = n
				break
			}
		}
		i += used
	}
	return players, dollars
}
