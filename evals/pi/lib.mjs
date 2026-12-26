// Shared by the Pi evals: throwaway auctions with their own ports and logs. The
// party and practice logs are never opened.
import { spawn, execFileSync } from "node:child_process";
import fs from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";

export const root = path.resolve(import.meta.dirname, "../..");

const buyers = ["ivy", "nora", "gus", "winnie", "beatrix", "silas", "tessa", "oscar"];
const start = { action: "start" }, sold = { action: "sold" };
const bid = (player, amount, override) => ({ action: "bid", player, amount, override });
const sell = (n) => buyers.slice(0, n).flatMap((p, i) =>
  [start, bid(p, 20), sold, ...(i === 4 && n > 5 ? [{ action: "payout" }, { action: "continue" }, { action: "resume", optional: true }] : [])]);
const settling = [start, bid("ben", 120, true), sold];
export const states = {
  ready: [], open: [start], paused: [start, bid("ben", 40), { action: "pause" }],
  bid: [start, bid("ben", 40)], bid2: [start, bid("ben", 40), bid("ivy", 45)],
  settling, settled: [...settling, { action: "transfer", from: "winnie", player: "ben", amount: 20 }],
  payout: sell(5), change: [...sell(5), { action: "payout" }],
  steal_due: sell(8), steal_pick: [...sell(8), start, bid("ben", 25), sold],
  muted: [start, { action: "mute" }], jokes_off: [start, { action: "toggle_banter" }],
  gift: [],
};

export const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "pi-evals-"));
export const children = new Set();
const cleanup = () => { for (const c of children) c.kill("SIGKILL"); fs.rmSync(tmp, { recursive: true, force: true }); };
process.on("exit", cleanup);
for (const sig of ["SIGINT", "SIGTERM"]) process.on(sig, () => process.exit(130));

const noVoice = path.join(tmp, "speech");
fs.mkdirSync(noVoice);
for (const f of ["LFM3-Audio-2B-Q4_K_M.gguf", "mmproj-LFM3-Audio-2B-Q8_0.gguf"]) fs.writeFileSync(path.join(noVoice, f), "");

const binary = path.join(tmp, "auction");
execFileSync("go", ["build", "-o", binary, "."], { cwd: root, stdio: "inherit" });

// plain makes two actions easy to compare: false and missing are the same.
export const plain = (a) => JSON.stringify(Object.entries(a).filter(([, v]) => v !== false && v !== undefined).sort());
// actions lists what Pi did, from its log, without the reads.
export const actions = (dir) => fs.readFileSync(path.join(dir, "pi.log"), "utf8").split("\n").filter(Boolean).map((l) => JSON.parse(l)).filter((e) => !e.tool.startsWith("read_"));
export const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const freePort = () => new Promise((resolve) => {
  const s = net.createServer().listen(0, "127.0.0.1", () => { const { port } = s.address(); s.close(() => resolve(port)); });
});

export async function openAuction(dir, args = []) {
  const port = await freePort();
  // Pi and the jokes share the model. Without Pi a dead address is enough to give
  // the jokes switch something to switch. The voice
  // model here is two empty files, so the jokes stop after two tries.
  const model = args.includes("-pi") ? process.env.MODEL_URL ?? "http://127.0.0.1:8081/v1" : "http://127.0.0.1:9/v1";
  const child = spawn(binary, ["-addr", `127.0.0.1:${port}`, "-log", path.join(dir, "log.jsonl"), "-prizes", path.join(root, "prizes.csv"), "-players", path.join(root, "players.csv"),
    "-show=false", "-voice", process.env.VOICE_DIR ?? path.join(dir, "none"), "-model-url", model, "-model", process.env.MODEL_NAME ?? "qwen3.8-27b", ...args],
    { cwd: root, stdio: "ignore", env: { ...process.env, AUCTION_PI_HOME: path.join(dir, "pi"), SPEECH_MODEL_DIR: noVoice } });
  children.add(child);
  const base = `http://127.0.0.1:${port}`;
  for (let i = 0; i < 100; i++) {
    try { if ((await fetch(`${base}/host`)).ok) return { child, port, base }; } catch { /* not up yet */ }
    await sleep(50);
  }
  throw new Error("the auction did not start");
}

export async function close(child) {
  if (child.exitCode === null) { const gone = new Promise((r) => child.once("exit", r)); child.kill(); await gone; }
  children.delete(child);
}

// An item reaches the gift phase after two rounds without a bid. Waiting for that
// takes half an hour, so those rounds are written into the case's own log.
export async function toGift(dir) {
  await close((await openAuction(dir)).child);
  const log = path.join(dir, "log.jsonl");
  let seq = 1, at = Date.now() - 3600e3;
  const lines = [...Array.from({ length: 29 }, (_, i) => i + 1), 1]
    .flatMap((lot) => ["start", "unsold"].map((type) => JSON.stringify({ seq: ++seq, time_ms: (at += 30000), type, lot })));
  fs.appendFileSync(log, lines.join("\n") + "\n");
}


export async function post(base, route, body) {
  const res = await fetch(base + route, { method: "POST", headers: { Origin: base, "Content-Type": "application/json" }, body: JSON.stringify(body) });
  return res.json();
}

// prepare brings a new auction to one of the states above.
export async function prepare(dir, state, args) {
  fs.mkdirSync(dir, { recursive: true });
  if (state === "gift") await toGift(dir);
  const app = await openAuction(dir, args);
  for (const { optional, ...action } of states[state]) {
    const reply = await post(app.base, "/api/host/action", action);
    if (!reply.ok && !optional) throw new Error(`setup ${state}: ${JSON.stringify(action)}: ${reply.message}`);
  }
  return app;
}

// atOnce runs work for every item, a few at a time.
export async function atOnce(limit, items, work) {
  const queue = items.map((item, i) => [item, i]);
  await Promise.all(Array.from({ length: limit }, async () => {
    for (let job; (job = queue.shift());) await work(...job);
  }));
}
