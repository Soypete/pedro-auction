// Package report derives disposable CSV snapshots from committed auction events.
package report

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Soypete/pedro-auction/internal/auction"
)

type Rows struct {
	Items, People, History [][]string
}

// Replay never issues a command or synthesizes a restart. Undo changes the
// current balances and ownership, but earlier history rows stay as written.
func Replay(events []auction.Event) (Rows, error) {
	if len(events) == 0 || events[0].Type != auction.EvInit {
		return Rows{}, fmt.Errorf("expected auction init event")
	}
	s := auction.NewState()
	names := map[string]string{}
	rows := Rows{
		Items:   [][]string{{"item", "name", "winner", "price", "gift", "stolen_by", "steal_price", "holder_now"}},
		People:  [][]string{{"person", "cash_now", "items_now", "spent", "received_payouts", "received_from_steals", "chipped_in"}},
		History: [][]string{{"time", "what", "item_or_steal", "person", "from", "amount", "pot_after", "bank", "total"}},
	}
	contributions := map[string]int{}
	payouts := 0
	for i, e := range events {
		if e.Seq != i+1 {
			return Rows{}, fmt.Errorf("event %d has sequence %d", i+1, e.Seq)
		}
		effect, sign := e, 1
		if e.Type == auction.EvUndo {
			target := s.UndoTarget()
			if target == 0 {
				return Rows{}, fmt.Errorf("event %d has nothing to undo", e.Seq)
			}
			effect, sign = events[target-1], -1
		}
		switch effect.Type {
		case auction.EvTransfer:
			contributions[effect.From] += sign * effect.Amount
		case auction.EvPayout:
			payouts += sign * effect.PerPerson
		}
		prev := s
		s = auction.Apply(s, e)
		if e.Type == auction.EvInit {
			for _, p := range s.Players {
				names[p.ID] = p.Name
			}
		}
		row := historyRow(prev, s, e, names)
		if e.Type == auction.EvUndo {
			// Use the original row, even when the undone sale cleared the lot.
			copy(row[2:6], rows.History[effect.Seq][2:6])
		}
		rows.History = append(rows.History, row)
	}
	winners := map[int]auction.Winner{}
	for _, w := range s.Winners {
		winners[w.Lot] = w
	}
	items := map[string][]string{}
	spent, received := map[string]int{}, map[string]int{}
	prizes := slices.Clone(s.Prizes)
	slices.SortFunc(prizes, func(a, b auction.Prize) int { return a.Lot - b.Lot })
	for _, p := range prizes {
		row := []string{strconv.Itoa(p.Lot), p.Name, "", "", "", "", "", ""}
		if w, ok := winners[p.Lot]; ok {
			buyer := w.Player
			if w.StolenFrom != "" {
				buyer = w.StolenFrom
				row[5], row[6] = names[w.Player], strconv.Itoa(w.StolenFor)
				received[buyer] += w.StolenFor
				spent[w.Player] += w.StolenFor
			}
			spent[buyer] += w.Price
			row[2], row[3], row[4], row[7] = names[buyer], strconv.Itoa(w.Price), "no", names[w.Player]
			if w.Gift {
				row[4] = "yes"
			}
			items[w.Player] = append(items[w.Player], row[0])
		}
		rows.Items = append(rows.Items, row)
	}
	for _, p := range s.Players {
		rows.People = append(rows.People, []string{
			p.Name, strconv.Itoa(p.Balance), strings.Join(items[p.ID], "; "),
			strconv.Itoa(spent[p.ID]), strconv.Itoa(payouts),
			strconv.Itoa(received[p.ID]), strconv.Itoa(contributions[p.ID]),
		})
	}
	return rows, nil
}

func historyRow(before, after auction.State, e auction.Event, names map[string]string) []string {
	what := strings.ReplaceAll(e.Type, "_", " ")
	item, amount := "", ""
	if e.Lot > 0 {
		item = strconv.Itoa(e.Lot)
	}
	if round := max(before.Steal, e.Steal); round > 0 {
		item = "Steal " + strconv.Itoa(round)
	}
	switch e.Type {
	case auction.EvInit:
		what = "auction opened"
	case auction.EvBid:
		what = "bid (phone)"
		if e.Voice {
			what = "bid (voice)"
		}
		amount = strconv.Itoa(e.Amount)
	case auction.EvTransfer:
		what = "chipped in"
		amount = strconv.Itoa(e.Amount)
	case auction.EvSold, auction.EvSettle:
		amount = strconv.Itoa(e.Price)
		if after.Phase == auction.PhaseSettling {
			what = "sold, awaiting payment"
		}
		if after.Phase == auction.PhaseStealPick {
			what = "won steal, awaiting choice"
		}
	case auction.EvGift:
		amount = "0"
	case auction.EvSteal:
		what = "stole item " + strconv.Itoa(e.Lot)
		amount = strconv.Itoa(e.Price)
	case auction.EvPayout:
		what = "payout of " + strconv.Itoa(e.PerPerson) + " each"
		amount = strconv.Itoa(e.Total)
	}
	total := after.Pot + after.Bank
	for _, p := range after.Players {
		total += p.Balance
	}
	return []string{
		time.UnixMilli(e.TimeMS).Local().Format("2006-01-02 15:04:05.000 MST"),
		what, item, names[e.Player], names[e.From], amount,
		strconv.Itoa(after.Pot), strconv.Itoa(after.Bank), strconv.Itoa(total),
	}
}
