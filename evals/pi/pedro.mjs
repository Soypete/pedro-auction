// Scores Ask Pedro through the real app: requests as speech-to-text writes them
// go to the phone's route, and Pi's own log says what happened.
//   node evals/pi/pedro.mjs [-v] [-at-once=N] [text to match]
import fs from "node:fs";
import path from "node:path";
import { atOnce, close, post, prepare, sleep, tmp } from "./lib.mjs";
import { watch } from "./watch.mjs";

const AT_ONCE = Number(process.argv.find((a) => a.startsWith("-at-once="))?.slice(9) ?? 4);
const verbose = process.argv.includes("-v");
const match = process.argv.slice(2).find((a) => !a.startsWith("-"));
const cases = JSON.parse(fs.readFileSync(path.join(import.meta.dirname, "pedro.json"), "utf8"))
  .filter((c) => !match || `${c.group} ${c.state} ${c.say}`.includes(match));
if (!cases.length) { console.error("No case matches."); process.exit(1); }

const plain = (o) => JSON.stringify(Object.entries(o).filter(([, v]) => v !== false && v !== undefined).sort());

async function runCase(c, i) {
  const dir = path.join(tmp, String(i));
  const app = await prepare(dir, c.state, ["-pi"]);
  const page = watch(app.base);
  try {
    if (!await page.until((s) => s.pedro?.ready)) throw new Error("Pi did not start");
    const asked = Date.now();
    const reply = await post(app.base, "/api/host/ask", { text: c.say });
    if (!reply.ok) throw new Error(reply.message);
    await page.until((s) => s.pedro.thinking);
    if (!await page.until((s) => !s.pedro.thinking, 15000)) throw new Error("no end");
    await sleep(50);
    const { answer, note, card, private: isPrivate } = page.state.pedro;
    const calls = fs.readFileSync(path.join(dir, "pi.log"), "utf8").split("\n").filter(Boolean).map((l) => JSON.parse(l)).filter((e) => !e.tool.startsWith("read_"));
    const done = calls.filter((e) => e.result === "ok" || e.result === "needs tap");
    const got = done.map((e) => plain({ tool: e.tool, ...e.args, tap: e.result === "needs tap" })), want = c.want.map(plain);
    let result = "correct";
    if (note) result = "ERROR";
    else if (got.join() !== want.join()) result = got.every((g, k) => g === want[k]) ? "no action" : "WRONG ACTION";
    else if ((c.answer && !new RegExp(c.answer, "i").test(answer)) || (c.private && !isPrivate) || (c.want.some((w) => w.tap) && !card)) result = "bad answer";
    const first = done[0] && new Date(done[0].time).getTime() + done[0].ms - asked;
    return { c, result, calls, answer: answer || note, isPrivate, first, whole: Date.now() - asked };
  } finally {
    page.close();
    await close(app.child);
  }
}

const began = Date.now(), results = [];
await atOnce(AT_ONCE, cases, async (c, i) => {
  let r;
  try { r = await runCase(c, i); } catch (err) { r = { c, result: "ERROR", calls: [], answer: String(err) }; }
  results.push(r);
  if (verbose || r.result !== "correct") {
    console.log(`${r.result.padEnd(12)} [${r.c.group}] ${JSON.stringify(r.c.say)} -> ${r.calls.map((e) => `${e.tool}${JSON.stringify(e.args)}=${e.result}`).join(" ") || "no call"}\n             ${r.isPrivate ? "(phone only) " : ""}${JSON.stringify(r.answer)}`);
  }
});
const count = (name) => results.filter((r) => r.result === name).length;
const median = (list) => list.sort((a, b) => a - b)[Math.floor(list.length / 2)];
console.log(`${results.length} requests in ${Math.round((Date.now() - began) / 1000)} s: ${count("correct")} correct, ${count("WRONG ACTION")} WRONG ACTION, ${count("no action")} no action, ${count("bad answer")} bad answer, ${count("ERROR")} errors.`);
console.log(`Median from request to action ${median(results.map((r) => r.first).filter(Boolean))} ms, to the end of the answer ${median(results.map((r) => r.whole).filter(Boolean))} ms.`);
process.exitCode = count("correct") === results.length ? 0 : 1;
