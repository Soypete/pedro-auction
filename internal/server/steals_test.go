package server_test

import (
	"testing"
	"time"
)

func TestFullAuctionWithSteals(t *testing.T) {
	p := partyWithVoice(t, "", "", 8, 16, 24)
	p.steals = nil // all restarts must get the schedule from the log
	rounds, payouts := 0, 0
	for n := 1; n <= 29; n++ {
		p.act("start")
		p.want("item", p.state.Lot.Number, n)
		p.bid(p.state.Players[n-1].ID, 60)
		p.act("sold")
		p.want("completed", p.state.Completed, n)
		if n%5 == 0 {
			p.phase("payout")
			payouts++
			p.payoutIfDue()
		} else if p.state.Payout != nil {
			t.Fatal("extra payout")
		}
		due := n%8 == 0
		p.want("steal next", p.state.StealNext, due)
		if !due {
			continue
		}
		rounds++
		p.act("start")
		p.phase("bidding")
		p.want("round", p.state.Steal.Number, rounds)
		p.want("total rounds", p.state.Steal.Total, 3)
		p.want("opening bid", p.state.MinBid, 20)
		p.want("queued item", p.state.Upcoming[0], n+1)
		p.refused("bid_too_low", bid("ivy", 15))
		player := p.state.Players[n-1].ID
		p.bid(player, 25)
		if rounds == 1 {
			p.wait(30 * time.Second)
			p.phase("going_once")
			p.restart(60000)
			p.phase("bidding")
			p.want("paused", p.state.Paused, true)
			p.want("bid", p.state.HighBid, 25)
			p.act("resume")
		}
		holder := p.state.Winners[rounds-1].Player
		pot, buyerCash, holderCash := p.state.Pot, p.state.balance(player), p.state.balance(holder)
		p.wait(34 * time.Second)
		p.phase("steal_pick")
		if rounds == 1 {
			p.restart(1000)
			p.phase("steal_pick")
		}
		p.want("choices", len(p.state.Stealable), n-rounds)
		p.want("first available", p.state.Stealable[0].Lot, rounds)
		p.want("holder", p.state.Stealable[0].Player, holder)
		p.want("no debit yet", p.state.balance(player), buyerCash)
		p.want("no credit yet", p.state.balance(holder), holderCash)
		for _, lot := range []int{n, n + 1, 999, 0, rounds - 1} {
			p.refused("not_stealable", action{"action": "steal", "lot": lot})
		}
		before := p.log.saved
		p.do(action{"action": "steal", "lot": rounds})
		p.want("single event", p.log.saved-before, 1)
		p.phase("ready")
		p.want("pot", p.state.Pot, pot)
		p.want("holder paid", p.state.balance(holder), holderCash+25)
		p.want("buyer paid", p.state.balance(player), buyerCash-25)
		p.want("item count", p.state.Completed, n)
		p.want("not repeated", p.state.StealNext, false)
		w := p.state.Winners[rounds-1]
		p.want("new holder", w.Player, player)
		p.want("previous holder", w.StolenFrom, holder)
		p.want("original price", w.Price, 60)
		p.want("steal price", w.StolenFor, 25)
	}
	p.phase("trade")
	p.want("payouts", payouts, 5)
	p.want("rounds", rounds, 3)
	p.want("total lots", p.state.TotalLots, 29)
	p.restart(1000)
	p.phase("trade")
	p.want("final item count", p.state.Completed, 29)
	p.want("final pot", p.state.Pot, 29*60-5*290)
}
