// A whole auction on the real app with Pedro on: 29 items, 3 steals, 5 payouts,
// $3,600 after every event, and Pi killed in the middle of a request halfway.
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { close, post, prepare, tmp } from "./lib.mjs";
import { watch } from "./watch.mjs";

const dir = path.join(tmp, "full");
const app = await prepare(dir, "ready", ["-pi"]);
let states = 0;
const totals = new Set();
const page = watch(app.base, (s) => { states++; totals.add(s.players.reduce((n, p) => n + p.balance, 0) + s.pot + s.bank); });
const fail = (why) => { console.error(`FAIL ${why}`, JSON.stringify({ phase: page.state?.phase, pedro: page.state?.pedro })); process.exit(1); };
const act = async (action, extra, query = "") => {
  const r = await post(app.base, `/api/host/action${query}`, { action, ...extra });
  if (!r.ok) fail(`${action}: ${r.message}`);
};
const until = async (what, wanted, ms) => { if (!await page.until(wanted, ms)) fail(what); };
const answered = [];
async function ask(text) {
  const began = Date.now();
  const r = await post(app.base, "/api/host/ask", { text });
  if (!r.ok) fail(`ask: ${r.message}`);
  await until("an end", (s) => s.pedro.heard === text && !s.pedro.thinking, 15000);
  answered.push({ text, says: page.state.pedro.answer || page.state.pedro.note, ms: Date.now() - began });
}
const piPid = () => execFileSync("pgrep", ["-P", String(app.child.pid)]).toString().trim().split("\n")[0];

await until("Pi ready", (s) => s.pedro?.ready);
const ids = page.state.players.map((p) => p.id);
let steals = 0, payouts = 0, sold = 0, killed = false, slowest = 0;
while (page.state.phase !== "trade") {
  const s = page.state;
  if (s.phase === "ready") {
    if (sold === 3) await ask("start the next one"); else await act("start");
    await until("bidding", (n) => n.phase === "bidding");
    if (page.state.steal) {
      await act("bid", { player: "ben", amount: 20 });
      await act("sold");
      await until("steal pick", (n) => n.phase === "steal_pick");
      const lot = page.state.stealable[0].lot;
      if (steals === 1) {
        await ask(`ben takes item ${lot}`);
        if (page.state.phase !== "steal_pick" || !page.state.pedro.card) fail("the steal must wait for a tap");
        await act("steal", {}, `?card=${page.state.pedro.card.id}&answer=yes`);
      } else await act("steal", { lot });
      steals++;
      await until("after the steal", (n) => n.phase !== "steal_pick");
      continue;
    }
    if (sold === 14) { // Pi dies in the middle of a request; the auction must not notice.
      const pid = piPid();
      await post(app.base, "/api/host/ask", { text: "who won item four" });
      process.kill(Number(pid), "SIGKILL");
      killed = true;
    }
    const began = Date.now();
    await act("bid", { player: ids[sold], amount: 20 });
    await act("sold");
    slowest = Math.max(slowest, Date.now() - began);
    sold++;
    await until("sale", (n) => n.completed === sold);
    if (sold === 15) {
      await until("a note about the lost request", (n) => !n.pedro.thinking && n.pedro.note);
      await until("Pi back", (n) => n.pedro.ready, 15000);
      if (piPid() === "") fail("no new Pi");
      await ask("tell me who won item four");
      if (!/gus/i.test(answered.at(-1).says)) fail(`wrong answer after the restart: ${answered.at(-1).says}`);
    }
  } else if (s.phase === "payout") {
    if (payouts === 1) {
      await ask("pay everybody out");
      if (page.state.phase !== "payout" || !page.state.pedro.card) fail("the payout must wait for a tap");
      await act("payout", {}, `?card=${page.state.pedro.card.id}&answer=yes`);
    } else await act("payout");
    payouts++;
    await until("change", (n) => n.phase !== "payout");
  } else if (s.phase === "making_change") {
    await act("continue");
    await until("next", (n) => n.phase !== "making_change");
  } else fail("an unexpected phase");
}
page.close();
await close(app.child);
const rows = fs.readFileSync(path.join(dir, "log-history.csv"), "utf8").replace(/^\ufeff/, "").trim().split(/\r?\n/).slice(1);
const wrong = rows.filter((r) => !/,"?3600"?$/.test(r));
const mode = (fs.statSync(path.join(dir, "pi.log")).mode & 0o777).toString(8);
const log = fs.readFileSync(path.join(dir, "pi.log"), "utf8");
if (answered.some((a) => log.includes(a.text))) fail("pi.log has what was said");
for (const a of answered) console.log(`  ${a.ms} ms  ${a.text} -> ${a.says}`);
console.log(`${sold} items, ${steals} steals, ${payouts} payouts, ${rows.length} events, ${states} states; totals seen: $${[...totals]}; rows not $3,600: ${wrong.length}; Pi killed: ${killed}; slowest bid and sale: ${slowest} ms; pi.log mode ${mode}`);
if (sold !== 29 || steals !== 3 || payouts !== 5 || wrong.length || totals.size !== 1 || !totals.has(3600) || mode !== "600") fail("the numbers");
console.log("PASS");
process.exit(0);
