package auction

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// sampleGuests is the list at the top of the repository, which must always load.
func sampleGuests(t *testing.T) []Guest {
	t.Helper()
	f, err := os.Open("../../players.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	guests, err := LoadGuests(f)
	if err != nil {
		t.Fatal(err)
	}
	return guests
}

func TestLoadGuests(t *testing.T) {
	t.Parallel()
	list := func(lines ...string) string {
		for i := len(lines); i < seats; i++ {
			lines = append(lines, "Guest"+string(rune('a'+i/26))+string(rune('a'+i%26))+",")
		}
		return "\ufeffname,sounds_like\r\n" + strings.Join(lines, "\r\n")
	}
	guests, err := LoadGuests(strings.NewReader(list("Nora, Norah  NORAH nora norra ")))
	if err != nil {
		t.Fatal(err)
	}
	if g := guests[0]; g.Name != "Nora" || !slices.Equal(g.SoundsLike, []string{"norah", "norra"}) || guests[1].SoundsLike != nil {
		t.Fatalf("got %+v", guests[:2])
	}
	if _, err := LoadGuests(strings.NewReader(strings.ReplaceAll(strings.Replace(list(), ",sounds_like", "", 1), ",", ""))); err != nil {
		t.Error("names alone:", err)
	}
	for problem, file := range map[string]string{
		"the file is empty": "",
		"header":            "nickname\nNora\n",
		"28 players":        list()[:strings.LastIndex(list(), "\r\n")],
		"30 players":        list() + "\nNora,",
		"there twice":       list("Nora,", "nora,"),
		"one word":          list("Aunt Nora,"),
		"letters a to z":    list("Zoë,"),
		"2 to 12":           list("N,"),
		"too many commas":   list("Nora,norah,norra"),
		"sounds_like has":   list("Nora,no-ra"),
	} {
		if _, err := LoadGuests(strings.NewReader(file)); err == nil || !strings.Contains(err.Error(), problem) {
			t.Errorf("%s: %v", problem, err)
		}
	}
}
