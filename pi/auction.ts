// The auction's HTTP side: the same host action route the phone uses, on this
// computer only. The host key is not needed here and is never read.
import http from "node:http";

export type Reply = { ok: boolean; code?: string; message?: string };

const TIMEOUT_MS = 5000;

export class Auction {
  #base: URL;
  #headers: Record<string, string>;

  // The token marks every call as Pi's. The app lets only the Pi it started act,
  // within one request; any other may only look.
  constructor(base: string, token = "terminal") {
    this.#headers = { "X-Pedro-Token": token };
    this.#base = new URL(base);
    if (this.#base.protocol !== "http:" || this.#base.hostname !== "127.0.0.1") {
      throw new Error("AUCTION_URL must be http://127.0.0.1:<port>");
    }
  }

  act(command: Record<string, unknown>): Promise<Reply> {
    const body = JSON.stringify(command);
    return this.#request("POST", "/api/host/action", body, (text, ended) => {
      if (!ended) return undefined;
      return JSON.parse(text) as Reply;
    });
  }

  report(name: string): Promise<string> {
    return this.#request("GET", `/api/host/report/${encodeURIComponent(name)}`, undefined, (text, ended) => (ended ? text : undefined), "read_report");
  }

  // state reads the first event of the host page's stream, then hangs up. tool is
  // set when the model asked for it, so that Kei can be asked first.
  state(tool?: string): Promise<any> {
    return this.#request("GET", "/api/host/events", undefined, (text) => {
      const event = text.split("\n\n").slice(0, -1).find((e) => e.startsWith("data: "));
      return event && JSON.parse(event.slice("data: ".length));
    }, tool);
  }

  #request<T>(method: string, path: string, body: string | undefined, read: (text: string, ended: boolean) => T | undefined, tool?: string): Promise<T> {
    return new Promise((resolve, reject) => {
      const headers: Record<string, string | number> = { ...this.#headers };
      if (tool) headers["X-Pedro-Tool"] = tool;
      if (body !== undefined) { headers["Content-Type"] = "application/json"; headers["Content-Length"] = Buffer.byteLength(body); }
      const req = http.request(new URL(path, this.#base), { method, headers, agent: false }, (res) => {
        let text = "";
        if (method === "GET" && res.statusCode !== 200) return finish(() => reject(new Error(`HTTP ${res.statusCode}`)));
        const take = (ended: boolean) => {
          try {
            const value = read(text, ended);
            if (value !== undefined) finish(() => resolve(value));
            else if (ended) finish(() => reject(new Error("the answer was cut off")));
          } catch {
            finish(() => reject(new Error(`unexpected answer (HTTP ${res.statusCode})`)));
          }
        };
        res.setEncoding("utf8");
        res.on("data", (chunk) => { text += chunk; take(false); });
        res.on("end", () => take(true));
        res.on("error", (err) => finish(() => reject(err)));
      });
      const timer = setTimeout(() => finish(() => reject(new Error("no answer in time"))), TIMEOUT_MS);
      const finish = (settle: () => void) => { clearTimeout(timer); settle(); req.destroy(); };
      req.on("error", (err) => finish(() => reject(err)));
      req.end(body);
    });
  }
}

// brief is the state without clock timestamps, for the model. It goes out with every
// prompt, so it leaves out balances and everything that shows who is short or has no
// prize. The people report has those, for a question that needs them.
export function brief(s: any): string {
  return JSON.stringify({
    phase: s.phase, paused: s.paused, muted: s.muted, banter_on: s.banter_on, effects_on: s.effects_on, seconds_left: Math.ceil(s.remaining_ms / 1000),
    item: s.lot, steal: s.steal, steal_next: s.steal_next, stealable: s.stealable,
    voice_bids: s.voice_bids, asked: s.asked,
    high_bid: s.high_bid, high_bidder: s.high_bidder, next_minimum_bid: s.min_bid,
    pot: s.pot, payout: s.payout, items_sold: s.completed, items_total: s.total_lots, can_undo: s.can_undo,
    players: s.players.map((p: any) => ({ id: p.id, name: p.name, sounds_like: p.sounds_like })),
    winners: s.winners.map((w: any) => ({ lot: w.lot, item: w.name, player: w.player, price: w.price, gift: w.gift })),
  });
}
