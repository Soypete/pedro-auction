package listen

import "testing"

func TestAmount(t *testing.T) {
	for s, want := range map[string]int{"thirty-five": 35, "35": 35, "$35": 35, "a hundred and five": 105, "one twenty": 120, "thirty five dollars": 35, "Thirty, no, thirty-five!": 35, "I bid twenty.": 20, "five hundred": 500, "two hundred ninety-five dollars!": 295} {
		if n, ok := Amount(s); !ok || n != want {
			t.Errorf("%q got %d, %v", s, n, ok)
		}
	}
	for _, s := range []string{"", "5", "fifteen", "21", "twenty two", "505", "five hundred five", "-35", "35.50", "thirty, forty", "30 or 35", "maybe 35", "35?", "no thirty", "Sold for $35!", "The jackpot just sneezed! Thirty dollars each!", "35 no 40 no 45"} {
		if n, ok := Amount(s); ok || n != 0 {
			t.Errorf("%q got %d", s, n)
		}
	}
}
