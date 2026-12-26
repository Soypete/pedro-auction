import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import http from "node:http";
import test from "node:test";
import { Auction } from "./auction.ts";
import extension from "./extension.ts";
import { amountsIn, asksOverride, Turn } from "./turn.ts";

test("amounts are read from digits and words", () => {
  const cases = [["Ben 25", [25]], ["$1,000 or $45!", [1000, 45]], ["twenty five", [25]], ["forty-five", [45]], ["a hundred and twenty", [120]],
    ["one hundred five", [105]], ["twenty for Ben, thirty for Ivy", [20, 30]], ["Beatrix ten fifteen", [10, 15]], ["he bids", []]];
  for (const [text, want] of cases) assert.deepEqual([...amountsIn(text)], want, text);
});

test("an override must be asked for", () => {
  for (const yes of ["Ben 120, override", "yes, override it", "no problem, override"]) assert.equal(asksOverride(yes), true, yes);
  for (const no of ["Ben 120", "don't override", "no override please", "Ben 120 anyway"]) assert.equal(asksOverride(no), false, no);
});

test("a refusal stops the rest of the turn, and the host's next words clear it", () => {
  const turn = new Turn();
  turn.hostSaid("Ben 120, override");
  assert.equal(turn.objection({ amount: 120, override: true }), undefined);
  assert.match(turn.objection({ amount: 125 }), /did not say that amount/);
  turn.refused();
  assert.match(turn.objection({}), /earlier action/);
  turn.hostSaid("ok");
  assert.equal(turn.objection({}), undefined);
  assert.match(turn.objection({ amount: 120, override: true }), /override/);
});

test("only this computer is ever called", () => {
  for (const bad of ["http://192.168.50.5:8080", "https://127.0.0.1", "http://example.com"]) assert.throws(() => new Auction(bad), /127\.0\.0\.1/);
});

// load runs the extension against a stand-in app.
async function load(t, reply, token, all = true) {
  if (all) process.env.PI_EVAL = "1"; else delete process.env.PI_EVAL;
  const posts = [];
  if (token) process.env.PEDRO_TOKEN = token; else delete process.env.PEDRO_TOKEN;
  const app = http.createServer(async (req, res) => {
    let body = "";
    for await (const c of req) body += c;
    if (req.method === "POST") { posts.push({ url: req.url, headers: req.headers, body: JSON.parse(body) }); return reply(res); }
    res.write('event: ping\ndata:1\n\ndata: {"phase":"ready","remaining_ms":0,"shortfall":20,"no_prize":["Ivy"],"players":[{"id":"ben","name":"Ben","balance":35}],"winners":[]}\n\n');
  });
  await new Promise((r) => app.listen(0, "127.0.0.1", r));
  t.after(() => { app.closeAllConnections(); app.close(); });
  Object.assign(process.env, { AUCTION_URL: `http://127.0.0.1:${app.address().port}`, MODEL_NAME: "m", MODEL_URL: "http://127.0.0.1:9/v1" });
  const tools = new Map(), on = {};
  let active;
  extension({ registerTool: (x) => tools.set(x.name, x), registerProvider() {}, setActiveTools: (names) => { active = names; }, on: (n, f) => { on[n] = f; } });
  return { posts, tools, on, active: () => active, say: (content) => on.message_start({ message: { role: "user", content } }), call: (n, args = {}) => tools.get(n).execute("id", args) };
}

test("every listed tool is registered and posts its own action to the phone's route", async (t) => {
  const pi = await load(t, (res) => res.end('{"ok":true}'));
  const listed = JSON.parse(readFileSync(new URL("./tools.json", import.meta.url))).map((x) => x.name);
  assert.deepEqual([...pi.tools.keys()], listed);
  pi.say([{ type: "text", text: "Ben 25" }]);
  const actions = listed.filter((n) => !n.startsWith("read_"));
  for (const name of actions) await pi.call(name, name === "bid" ? { player: " Ben", amount: 25 } : {});
  assert.deepEqual(pi.posts.map((p) => p.body.action), actions);
  assert.ok(pi.posts.every((p) => p.url === "/api/host/action" && !p.headers.cookie && !p.headers.authorization && p.headers["x-pedro-token"] === "terminal"));
  assert.deepEqual(pi.posts.find((p) => p.body.action === "bid").body, { action: "bid", player: "ben", amount: 25 });
  assert.match((await pi.call("read_state")).content[0].text, /"phase":"ready"/);
});

test("in a terminal Pi can only look", async (t) => {
  const pi = await load(t, (res) => res.end('{"ok":true}'), undefined, false);
  assert.deepEqual([...pi.tools.keys()], ["read_state", "read_report"]);
  const { systemPrompt } = await pi.on.before_agent_start();
  assert.match(systemPrompt, /cannot change anything/);
  // Every prompt and read_state go to the model: nobody's money may be in them.
  for (const sent of [systemPrompt.split("wrote this message:")[1], (await pi.call("read_state")).content[0].text]) {
    assert.match(sent, /"name":"Ben"/);
    assert.doesNotMatch(sent, /balance|35|shortfall|no_prize|Ivy/);
  }
});

test("the app's refusal reaches Pi word for word and is not retried", async (t) => {
  const pi = await load(t, (res) => { res.statusCode = 409; res.end('{"ok":false,"code":"over_balance","message":"Ben has $60"}'); });
  pi.say("Ben 80");
  await assert.rejects(pi.call("bid", { player: "ben", amount: 80 }), { message: "Ben has $60" });
  await assert.rejects(pi.call("bid", { player: "ben", amount: 80, override: true }), /earlier action/);
  assert.equal(pi.posts.length, 1);
});

test("a lost answer is reported as unknown, and nothing more is sent", async (t) => {
  const pi = await load(t, (res) => res.destroy());
  pi.say("sold");
  await assert.rejects(pi.call("sold"), /may or may not have worked/);
  await assert.rejects(pi.call("sold"), /earlier action/);
  assert.equal(pi.posts.length, 1);
});

test("typed shell commands are answered, not run", async (t) => {
  const pi = await load(t, (res) => res.end());
  assert.equal(pi.on.user_bash({ command: "ls" }).result.exitCode, 1);
});

test("as Pedro every call carries the token and the state has no balances", async (t) => {
  const pi = await load(t, (res) => { res.statusCode = 409; res.end('{"ok":false,"code":"needs_tap","message":"The phone now shows: Sell to Ben for $40"}'); }, "secret-token");
  pi.say("sold");
  const reply = await pi.call("sold");
  assert.match(reply.content[0].text, /Not done yet.*Sell to Ben/);
  assert.equal(reply.terminate, true);
  assert.equal(pi.posts[0].headers["x-pedro-token"], "secret-token");
  assert.match((await pi.call("sold")).content[0].text, /^Refused\. .*earlier action/);
  assert.equal(pi.posts.length, 1);
  const state = (await pi.call("read_state")).content[0].text;
  assert.match(state, /"name":"Ben"/);
  assert.doesNotMatch(state, /balance|35|shortfall|no_prize|Ivy/);
  const kept = pi.on.context({ messages: [{ role: "user", content: "a" }, { role: "assistant" }, { role: "user", content: "b" }, { role: "toolResult" }] });
  assert.deepEqual(kept.messages.map((m) => m.role), ["user", "toolResult"]);
});

test("a moment of the auction gets the auctioneer's prompt, few tools and no state", async (t) => {
  const pi = await load(t, (res) => res.end('{"ok":true}'), "secret-token");
  const moment = await pi.on.before_agent_start({ prompt: "MOMENT: open. Next is item 2." });
  assert.equal(moment.systemPrompt, readFileSync(new URL("./auctioneer.md", import.meta.url), "utf8"));
  assert.doesNotMatch(moment.systemPrompt, /State when/);
  assert.deepEqual([...pi.active()].sort(), ["continue", "payout", "start"]);
  const question = await pi.on.before_agent_start({ prompt: "who is winning?" });
  assert.match(question.systemPrompt, /State when/);
  assert.equal(pi.active().length, pi.tools.size);
});
