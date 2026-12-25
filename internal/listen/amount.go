// Package listen suggests bid amounts for host confirmation. Evaluation clips
// use the auctioneer's clear voice, so expect lower scores in a real room.
// Ignore the mic while the auctioneer speaks or it will hear its own bids.
package listen

import (
	"strconv"
	"strings"
)

// Amount accepts only a complete bid or an explicit correction.
func Amount(text string) (int, bool) {
	s := strings.ToLower(strings.TrimSpace(text))
	s = strings.TrimRight(s, ".!")
	s = strings.Join(strings.Fields(strings.ReplaceAll(s, ",", " , ")), " ")
	for _, sep := range []string{" , no , ", " , no ", " no , ", " no "} {
		if before, after, ok := strings.Cut(s, sep); ok {
			if parse(before) == 0 {
				return 0, false
			}
			s = after
			break
		}
	}
	n := parse(s)
	if n < 20 || n > 500 || n%5 != 0 {
		return 0, false
	}
	return n, true
}

func parse(s string) int {
	s = strings.TrimPrefix(s, "i bid ")
	s = strings.TrimSuffix(s, " dollars")
	if n, ok := amounts[s]; ok {
		return n
	}
	digits := strings.TrimPrefix(s, "$")
	n, err := strconv.Atoi(digits)
	if err != nil || n <= 0 || strconv.Itoa(n) != digits {
		return 0
	}
	return n
}

// Enumerate the small vocabulary so extra words or competing numbers
// cannot be silently discarded.
var amounts = func() map[string]int {
	m := map[string]int{}
	units := strings.Fields("zero one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen")
	tens := strings.Fields("_ _ twenty thirty forty fifty sixty seventy eighty ninety")
	for h := 0; h <= 5; h++ {
		prefixes := []string{""}
		if h > 0 {
			prefixes = []string{units[h] + " hundred"}
			if h == 1 {
				prefixes = append(prefixes, "a hundred")
			}
		}
		for _, prefix := range prefixes {
			if h > 0 {
				m[prefix] = 100 * h
			}
			for r := 1; r < 100; r++ {
				var forms []string
				switch {
				case r < 20:
					forms = []string{units[r]}
				case r%10 == 0:
					forms = []string{tens[r/10]}
				default:
					forms = []string{tens[r/10] + " " + units[r%10], tens[r/10] + "-" + units[r%10]}
				}
				for _, form := range forms {
					n := 100*h + r
					if h == 0 {
						m[form] = n
						continue
					}
					m[prefix+" "+form] = n
					m[prefix+" and "+form] = n
					if r >= 10 {
						m[units[h]+" "+form] = n
					}
				}
			}
		}
	}
	return m
}()
