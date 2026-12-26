package server

import (
	"github.com/Soypete/pedro-auction/internal/auction"
)

// Decision is one line of Pedro's own log: what he wanted to do or say, and who
// allowed or stopped it. It never holds what a guest said, a blocked line, a
// balance or an address.
type Decision struct {
	Time     string         `json:"time"`
	Event    string         `json:"event"` // the moment, "question" when the host asked, "card", "host" or "terminal"
	Seq      int            `json:"seq"`   // the latest auction event when this was logged
	Tool     string         `json:"tool,omitempty"`
	Args     map[string]any `json:"args,omitempty"`
	Decision string         `json:"decision"`
	By       string         `json:"by,omitempty"`
	Card     int            `json:"card,omitempty"` // joins "waits for yes" to how it ended
	Reason   string         `json:"reason,omitempty"`
	Said     string         `json:"said,omitempty"` // a line that was spoken to everybody
	MS       int64          `json:"ms,omitempty"`   // since the moment was due or Pi was asked
}

const (
	allowed = "allowed"
	denied  = "denied"
	waiting = "waits for yes"
	appLine = "app goes on"
	toolSay = "say"
	byApp   = "app"        // the app's clock and fallback
	byCheck = "line check" // names, numbers and claims against the state
	byRules = "app rules"
	byKei   = "kei"
	byHost  = "host"
	codeKei = "kei_denied"
)

// decided logs one decision. The caller holds mu.
func (a *Auction) decided(d Decision) {
	if a.pedro.Decided == nil {
		return
	}
	d.Time, d.Seq = clock(a.now()), a.state.Seq
	a.pedro.Decided(d)
}

func arguments(c auction.Command) map[string]any {
	args := map[string]any{}
	for name, v := range map[string]string{"player": c.Player, "from": c.From} {
		if v != "" {
			args[name] = v
		}
	}
	for name, v := range map[string]int{"amount": c.Amount, "lot": c.Lot} {
		if v != 0 {
			args[name] = v
		}
	}
	if c.Override {
		args["override"] = true
	}
	return args
}
