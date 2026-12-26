package banter

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var numberWord = func() map[string]int {
	m := map[string]int{"hundred": 100, "thousand": 1000, "million": 1000000, "dozen": 12}
	for i, w := range strings.Fields("fourth fifth sixth seventh eighth ninth tenth eleventh twelfth thirteenth fourteenth fifteenth sixteenth seventeenth eighteenth nineteenth twentieth") {
		m[w] = 4 + i
	}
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

var lotNumber = func() *regexp.Regexp {
	var words []string
	for w := range numberWord {
		words = append(words, w)
	}
	slices.SortFunc(words, func(a, b string) int { return len(b) - len(a) })
	n := `(\d+|(?:` + strings.Join(words, "|") + `)(?:[ -](?:` + strings.Join(words, "|") + `))*)\b`
	return regexp.MustCompile(`\b(?:(?:items?|lots?)(?: (?:number|no\.?))?|number) ` + n + `|\bno\.? (\d+)`)
}()

// lotsAndAmounts tells the numbers of items from all the others.
func lotsAndAmounts(low string) (lots, amounts []int) {
	rest := lotNumber.ReplaceAllStringFunc(low, func(found string) string {
		m := lotNumber.FindStringSubmatch(found)
		n := m[1] + m[2]
		if n == "one" {
			lots = append(lots, 1)
		} else {
			lots = append(lots, numbers(n)...)
		}
		return " , "
	})
	return lots, numbers(rest)
}
