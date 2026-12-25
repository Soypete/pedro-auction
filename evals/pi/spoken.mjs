// Times Ask Pedro from the end of speech to the action, with computer voices and
// the real speech-to-text server, one request at a time. Needs macOS `say`.
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { close, post, prepare, tmp } from "./lib.mjs";
import { watch } from "./watch.mjs";

const SILENCE_MS = 460; // the page waits this long to know that a phrase is over
const requests = [["start the next one", "start"], ["Nora bids twenty five", "bid"], ["pause the clock please", "pause"], ["okay resume the clock", "resume"],
  ["undo that last bid", "undo"], ["turn the sound off", "mute"], ["turn the sound back on", "unmute"], ["nobody wants it, skip this one", "skip"],
  ["start the next one", "start"], ["Ophelia bids thirty dollars", "bid"], ["sold", "sold"]];
const voices = ["Samantha", "Daniel", "Karen"];
const dir = path.join(tmp, "spoken");
const app = await prepare(dir, "ready", ["-pi", "-stt-url", process.env.STT_URL ?? "http://127.0.0.1:9931"]);
const page = watch(app.base);
await page.until((s) => s.pedro?.ready);
const mic = (query, body) => fetch(`${app.base}/api/mic${query}`, { method: "POST", headers: { "Content-Type": "audio/wav", "X-Mic-Page": "eval" }, body });
const calls = () => fs.readFileSync(path.join(dir, "pi.log"), "utf8").split("\n").filter(Boolean).map((l) => JSON.parse(l)).filter((e) => !e.tool.startsWith("read_"));
await mic("?state=claim");
const times = [];
let right = 0;
for (const [i, [text, tool]] of requests.entries()) {
  const base = path.join(tmp, `say${i}`);
  execFileSync("say", ["-v", voices[i % voices.length], "-o", `${base}.aiff`, text]);
  execFileSync("afconvert", ["-f", "WAVE", "-d", "LEI16@16000", "-c", "1", `${base}.aiff`, `${base}.raw.wav`]);
  const raw = fs.readFileSync(`${base}.raw.wav`), at = raw.indexOf("data") + 8, pcm = raw.subarray(at);
  const head = Buffer.from("RIFF....WAVEfmt \x10\0\0\0\x01\0\x01\0\x80\x3e\0\0\0\x7d\0\0\x02\0\x10\0data....", "latin1");
  head.writeUInt32LE(36 + pcm.length, 4);
  head.writeUInt32LE(pcm.length, 40);
  await mic("?state=on");
  const before = calls().length;
  const open = await post(app.base, "/api/host/ask", { listen: true });
  if (!open.ok) { console.log(`not open: ${open.message}`); continue; }
  await new Promise((r) => setTimeout(r, pcm.length / 32)); // the time it takes to say it
  const spoken = Date.now();
  await mic("?pedro=1", Buffer.concat([head, pcm]));
  await page.until((s) => s.pedro.heard && !s.pedro.thinking && !s.pedro.listening, 14000);
  await new Promise((r) => setTimeout(r, 50));
  const made = calls().slice(before), ms = made[0] && new Date(made[0].time).getTime() + made[0].ms - spoken + SILENCE_MS;
  const good = made.length === 1 && made[0].tool === tool && ["ok", "needs tap"].includes(made[0].result);
  if (good) { right++; times.push(ms); }
  console.log(`${good ? "ok  " : "MISS"} ${ms ?? "-"} ms  ${JSON.stringify(page.state.pedro.heard)} -> ${made.map((m) => `${m.tool} ${m.result}`).join(", ") || page.state.pedro.answer || page.state.pedro.note}`);
}
page.close();
await close(app.child);
times.sort((a, b) => a - b);
console.log(`${right} of ${requests.length} right; end of speech to action: median ${times[times.length >> 1]} ms, slowest ${times.at(-1)} ms`);
process.exit(right === requests.length ? 0 : 1);
