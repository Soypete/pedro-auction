package listen

import (
	"slices"
	"strings"
	"testing"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/auctiontest"
)

func roster(t *testing.T, players []auction.Player) *Roster {
	t.Helper()
	r, err := NewRoster(players)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// people makes players from "name:sounds,like" words.
func people(list string) (players []auction.Player) {
	for _, entry := range strings.Fields(list) {
		id, like, _ := strings.Cut(entry, ":")
		p := auction.Player{ID: id, Name: id}
		if like != "" {
			p.SoundsLike = strings.Split(like, ",")
		}
		players = append(players, p)
	}
	return players
}

func TestSamplePlayers(t *testing.T) {
	players := auctiontest.Players(t)
	r := roster(t, players)
	for _, a := range players {
		for _, b := range players {
			want := []string{a.ID}
			if a.ID != b.ID {
				want = append(want, b.ID)
			}
			text := strings.ToUpper(a.ID) + "! " + b.Name + "."
			if got := r.Names(text); !slices.Equal(got, want) {
				t.Errorf("%q got %v want %v", text, got, want)
			}
		}
		for _, w := range a.SoundsLike {
			if got := r.Names(w); !slices.Equal(got, []string{a.ID}) {
				t.Errorf("%s got %v, want only %s", w, got, a.ID)
			}
		}
	}
	for text, id := range map[string]string{
		"It's Ben": "ben", "Ben, twenty dollars": "ben", "I'm Ivy": "ivy", "Yes, here, bid $35 for Gus": "gus", "it’s Clara, thirty-five dollars please": "clara",
	} {
		if got := r.Names(text); !slices.Equal(got, []string{id}) {
			t.Error(text, got)
		}
	}
	for _, text := range []string{"", "Unknown", "Sold to Ben!", "twenty dollars!", "Joe", "$25", "someone", "Bob", "John", "yes please bid twenty dollars for Ben", "time to eat",
		"crazy", "sorry", "happy birthday", "same here", "right", "where is Ivy", "yes please", "huge", "yucky", "lolly", "winner", "just", "then", "fine", "no", "candy", "mine"} {
		if got := r.Names(text); len(got) != 0 {
			t.Error(text, got)
		}
	}
}

// Whatever list people bring, a word that fits two of them is a question on the
// phone and never a bid for one.
func TestTwoPossiblePlayersAreATie(t *testing.T) {
	r := roster(t, people("mila:meela,mina milo:meelo,mina nora:lena lena jude judi luke lara:sara sara"))
	for word, want := range map[string][]string{
		"mina": {"mila", "milo"}, // listed for both
		"lena": {"nora", "lena"}, // one player's spelling is another's name
		"sara": {"lara", "sara"},
		"mile": {"mila", "milo"}, // close to both
		"judy": {"judi", "jude"}, // close to both, one more
	} {
		got := r.Names(word)
		if len(got) < 2 {
			t.Errorf("%s: %v is a guess, want a tie", word, got)
		}
		for _, id := range want {
			if !slices.Contains(got, id) {
				t.Errorf("%s: got %v, want %v", word, got, want)
			}
		}
	}
	for word, id := range map[string]string{"meela": "mila", "Meelo!": "milo", "MILA": "mila", "nora": "nora"} {
		if got := r.Names(word); !slices.Equal(got, []string{id}) {
			t.Errorf("%s: got %v, want %s", word, got, id)
		}
	}
}

func TestNamesThatMeanSomethingElse(t *testing.T) {
	for _, list := range []string{"hundred", "nora:twenty", "me", "next", "nora:start", "pedro", "petra", "nora:pedra", "nora:pedrow"} {
		if _, err := NewRoster(people("ben " + list)); err == nil {
			t.Errorf("accepted %s", list)
		}
	}
}

func TestASpellingStandsForThreePlayersAtMost(t *testing.T) {
	if got := roster(t, people("anna:jo bess:jo cara:jo")).Names("jo"); len(got) != 3 {
		t.Error("offered", got)
	}
	if _, err := NewRoster(people("anna:jo bess:jo cara:jo dora:jo")); err == nil {
		t.Error("the fourth player could never be picked by that word")
	}
}
