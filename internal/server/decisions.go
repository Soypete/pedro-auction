package server

import (
	"encoding/json"
	"slices"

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
	allowed  = "allowed"
	denied   = "denied"
	waiting  = "waits for yes"
	appLine  = "app goes on"
	toolShow = "run_show"
	toolSay  = "say"
	byApp    = "app"        // the app's clock and fallback
	byCheck  = "line check" // names, numbers and claims against the state
	byRules  = "app rules"
	byKei    = "kei"
	byHost   = "host"
	codeKei  = "kei_denied"
)

// decided logs one decision. The caller holds mu.
func (a *Auction) decided(d Decision) {
	if a.pedro.Decided == nil {
		return
	}
	d.Time, d.Seq = clock(a.now()), a.state.Seq
	d.Tool, d.Args = a.known(d.Tool, d.Args)
	a.pedro.Decided(d)
}

const unknown = "unknown"

// piTools are the tools Pi has, as in pi/tools.json.
var piTools = []string{"read_state", toolReport, auction.ActStart, auction.ActBid, auction.ActPause, auction.ActResume, auction.ActSold, auction.ActUndo,
	auction.ActSkip, auction.ActTransfer, auction.ActSettle, auction.ActGift, auction.ActPayout, auction.ActContinue, auction.ActSteal, auction.ActMute,
	auction.ActUnmute, "toggle_voice_bids", "ask", actToggleBanter, actToggleEffects}

// known keeps the words of a guest or of the model out of a log: of a tool call only
// a real tool's name, real players, numbers and yes or no are left.
func (a *Auction) known(tool string, args map[string]any) (string, map[string]any) {
	if tool != "" && tool != toolSay && tool != toolShow && !slices.Contains(piTools, tool) {
		tool = unknown
	}
	kept := map[string]any{}
	for name, v := range args {
		switch v := v.(type) {
		case int, float64, bool:
		case string:
			switch name {
			case "player", "from":
				if !slices.ContainsFunc(a.state.Players, func(p auction.Player) bool { return p.ID == v }) {
					kept[name] = unknown
					continue
				}
			case "name":
				if _, ok := a.pedro.Reports[v]; !ok {
					kept[name] = unknown
					continue
				}
			default:
				continue
			}
		default:
			continue
		}
		if slices.Contains([]string{"player", "from", "name", "amount", "lot", "override"}, name) {
			kept[name] = v
		}
	}
	if len(kept) == 0 {
		return tool, nil
	}
	return tool, kept
}

// KnownCall is a tool call of Pi's as it may be logged.
func (a *Auction) KnownCall(tool string, raw json.RawMessage) (string, map[string]any) {
	var args map[string]any
	json.Unmarshal(raw, &args) // what is no object has nothing to keep
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.known(tool, args)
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
