// Package voice builds public auction announcements for offline playback.
package voice

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Lot intentionally includes only public fields.
type Lot struct {
	Number  int
	Name    string
	Wrapped bool
	Clue    string
}

type Line struct{ Key, Text string }

// words covers zero through 999.
func words(n int) string {
	small := strings.Fields("zero one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen")
	if n < 20 {
		return small[n]
	}
	if n >= 100 {
		s := small[n/100] + " hundred"
		if n%100 != 0 {
			s += " " + words(n%100)
		}
		return s
	}
	s := strings.Fields("_ _ twenty thirty forty fifty sixty seventy eighty ninety")[n/10]
	if n%10 != 0 {
		s += "-" + small[n%10]
	}
	return s
}

// Match decimals and grouped numbers as a unit so we never rewrite a fragment.
var numberToken = regexp.MustCompile(`\b[0-9]+([.,][0-9]+)*\b`)

func spokenNumbers(text string) string {
	return numberToken.ReplaceAllStringFunc(text, func(token string) string {
		n, err := strconv.Atoi(token)
		if err != nil || n > 500 {
			return token
		}
		return words(n)
	})
}

var dollarAmount = regexp.MustCompile(`\$ ?([0-9]+)( dollars?)?`)

// Spoken writes numbers and prices as the voice should say them.
func Spoken(text string) string {
	return spokenNumbers(dollarAmount.ReplaceAllString(text, "$1 dollars"))
}

func AllLines(lots []Lot, players []string) []Line {
	var lines []Line
	add := func(key, text string) { lines = append(lines, Line{key, text}) }
	variants := func(group string, texts ...string) {
		for i, t := range texts {
			add(fmt.Sprintf("%s/%d", group, i+1), t)
		}
	}
	for _, name := range players {
		id := strings.ToLower(name)
		add("name/"+id, name+"!")
		variants("sold/"+id, "Sold to "+name+"! Fire the sprinkle cannons!", "Sold! "+name+" takes it! Do the jellybean jig!")
	}
	variants("sold", "Sold! Release the gummy bears!", "Sold! The chocolate crowd goes wild!", "Sold! Somebody high five a marshmallow!")
	variants("going_once", "Going once! Zoom!", "Going once! Buckle up!", "Going once! Drumroll!", "Going once! Hang on!")
	variants("going_twice", "Going twice! Whee!", "Going twice! Blast off!", "Going twice! Ding ding!", "Going twice! Last call!")
	for i := 10; i > 0; i-- {
		add(fmt.Sprintf("countdown/%d", i), words(i)+"!")
	}
	for i := 5; i <= 500; i += 5 {
		add(fmt.Sprintf("bid/%d", i), words(i)+" dollars!")
	}
	openers := []string{"Sound the trumpets!", "Hold your sprinkles!", "Roll out the licorice carpet!"}
	mysteries := []string{"Mystery time!", "Cue the mystery kazoo!", "Secret package incoming!"}
	for _, lot := range lots {
		i := int(uint(lot.Number-1) % uint(len(openers)))
		intro := openers[i]
		if lot.Wrapped {
			intro = mysteries[i]
		}
		add(fmt.Sprintf("intro/%d", lot.Number), strings.TrimSpace(intro+" "+spokenNumbers(lot.Name)+"! "+spokenNumbers(lot.Clue)))
	}
	for i := 10; i <= 100; i += 10 {
		add(fmt.Sprintf("payout/%d", i), "The jackpot just sneezed! "+words(i)+" dollars each!")
	}
	variants("pot_growing", "The pot is growing! Quick, fetch a bathtub!", "That pot is bubbling! Stand back, popcorn!", "The pot grows on! It's sprouting jellybeans!")
	variants("making_change", "Freeze like a popsicle! We're making change!", "Bank break! Our change machine runs on tickles!", "Making change! Cue the elevator kazoo!")
	variants("unsold", "Unsold! This one's taking a victory lap!", "Back in line! This treat wants another ride!", "Encore! Catch this candy on the rebound!")
	variants("gift", "Gift time! Cue the happy trombone!", "Special delivery from the candy fairy! It's a gift!", "Gift alert! Launch the rainbow parachute!")
	variants("trade", "Trade and share! Got a big haul? Make a friend's day!", "Open the swap shop! Trade a treat or share a favorite!", "Sharing time! Turn a candy mountain into a picnic!")
	variants("steal_intro", "Steal time! Win this round and pick a treat to take home!", "Steal time! Bid for a chance to scoop up a favorite!", "Steal time! Win a pick from the treats already handed out!")
	variants("steal_done", "Sweet steal! The last holder gets more money to bid with!", "Hooray for that steal! The previous holder gets fresh bidding money!", "What a scoop! The last holder gets money for more bids!")
	variants("prompt/first", "Ready to begin? Say start!", "Let's play! Say start!")
	variants("prompt/next", "Ready for the next item? Say next!", "More candy? Say next!", "Say next for another treat!")
	variants("prompt/steal", "It is steal time! Say start steal!", "Say start steal for a steal!")
	variants("prompt/name", "Who wants it? Say your name!", "Want it? Shout your name!")
	variants("prompt/payout", "Payout time! Host, check your phone.", "Host, check your phone!")
	variants("welcome", "Welcome to the candy auction! Start your snack engines!", "Candy fans, warm up those waving arms! Here we go!", "Welcome, sugar squad! Let the wrapper rumpus begin!")
	variants("finale", "That's a wrap! Give yourselves a thunderous crunch!", "Candy mission complete! Take a bow, sugar squad!", "The candy auction is over! Confetti crew, do your thing!")
	return lines
}
