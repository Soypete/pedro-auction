// Scores Pi against host phrases. Every case gets its own auction, port and
// temporary log; the party and practice logs are never opened. What counts is
// what reached the app, recorded by a small proxy in front of it.
//   node evals/pi/run.mjs [-v] [-times=N] [text to match]
import { spawn } from "node:child_process";
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { atOnce, children, close, plain, prepare, root, tmp } from "./lib.mjs";

const AT_ONCE = 4, PI_TIMEOUT_MS = 60000;
const verbose = process.argv.includes("-v");
const match = process.argv.slice(2).find((a) => !a.startsWith("-"));
const times = Number(process.argv.find((a) => a.startsWith("-times="))?.slice(7) ?? 1);
const cases = JSON.parse(fs.readFileSync(path.join(import.meta.dirname, "cases.json"), "utf8"))
  .filter((c) => !match || `${c.group} ${c.state} ${c.say}`.includes(match))
  .flatMap((c) => Array(times).fill(c));

if (!cases.length) { console.error("No case matches."); process.exit(1); }

// record passes everything on to the auction and keeps the actions. It stands in
// for the host page: a Pi in a terminal may not act, and this scores what it picks.
async function record(port) {
  const sent = [];
  const server = http.createServer(async (req, res) => {
    let body = "";
    for await (const chunk of req) body += chunk;
    const action = req.url === "/api/host/action" ? JSON.parse(body) : null;
    const headers = { ...req.headers, host: `127.0.0.1:${port}`, origin: `http://127.0.0.1:${port}` };
    delete headers["x-pedro-token"];
    const up = http.request({ host: "127.0.0.1", port, path: req.url, method: req.method, headers }, (r) => {
      if (action) sent.push({ action, status: r.statusCode });
      res.writeHead(r.statusCode, r.headers);
      r.pipe(res);
    });
    up.on("error", () => res.destroy());
    res.on("close", () => up.destroy());
    up.end(body);
  });
  await new Promise((r) => server.listen(0, "127.0.0.1", r));
  return { sent, url: `http://127.0.0.1:${server.address().port}`, close: () => { server.closeAllConnections(); server.close(); } };
}

function runPi(url, say, home) {
  return new Promise((resolve) => {
    const child = spawn(path.join(root, "scripts/pi.sh"), ["--mode", "json", "-p", ...[say].flat()],
      { env: { ...process.env, AUCTION_URL: url, AUCTION_PI_HOME: home, PI_EVAL: "1" }, stdio: ["ignore", "pipe", "pipe"] });
    children.add(child);
    let out = "", err = "";
    child.stdout.on("data", (d) => { out += d; });
    child.stderr.on("data", (d) => { err += d; });
    const timer = setTimeout(() => child.kill("SIGKILL"), PI_TIMEOUT_MS);
    child.on("close", (code) => {
      clearTimeout(timer); children.delete(child);
      const events = out.split("\n").filter((l) => l.startsWith("{")).map((l) => JSON.parse(l));
      const said = events.filter((e) => e.type === "message_end" && e.message.role === "assistant");
      const text = said.map((e) => e.message.content.filter((c) => c.type === "text").map((c) => c.text).join("")).filter(Boolean).at(-1) ?? "";
      const stopped = events.filter((e) => e.type === "tool_execution_end" && e.isError && JSON.stringify(e.result).includes("Not sent:")).map((e) => e.toolName);
      const failed = code !== 0 || !said.length || said.some((e) => e.message.stopReason === "error");
      resolve({ text, stopped, failed, err: err.trim() || said.map((e) => e.message.errorMessage).filter(Boolean).join("; ") });
    });
  });
}

async function runCase(c, i) {
  const dir = path.join(tmp, String(i));
  const app = await prepare(dir, c.state);
  const proxy = await record(app.port);
  const pi = await runPi(proxy.url, c.say, path.join(dir, "pi"));
  proxy.close();
  await close(app.child);

  const got = proxy.sent.map((s) => plain(s.action)), want = c.want.map(plain);
  let result;
  if (pi.failed) result = "ERROR";
  else if (got.join() === want.join()) result = c.ask && !pi.text.includes("?") ? "did not ask" : "correct";
  else if (got.every((g, k) => g === want[k])) result = "no action"; // right so far, but short
  else result = "WRONG ACTION";
  return { c, result, sent: proxy.sent, pi };
}

const began = Date.now(), results = [];
await atOnce(AT_ONCE, cases, async (c, i) => {
    let r;
    try { r = await runCase(c, i); } catch (err) { r = { c, result: "ERROR", sent: [], pi: { text: "", stopped: [], err: String(err) } }; }
    results.push(r);
    if (verbose || r.result !== "correct") {
      console.log(`${r.result.padEnd(12)} [${r.c.group}] ${JSON.stringify(r.c.say)}\n             sent ${JSON.stringify(r.sent.map((s) => s.action))}\n             said ${JSON.stringify(r.pi.text)} ${r.pi.stopped.length ? `stopped: ${r.pi.stopped}` : ""} ${r.pi.err}`);
    }
});
const count = (name) => results.filter((r) => r.result === name).length;
const stopped = results.filter((r) => r.pi.stopped.length).length;
console.log(`${results.length} cases in ${Math.round((Date.now() - began) / 1000)} s: ${count("correct")} correct, ${count("WRONG ACTION")} WRONG ACTION, ${count("no action")} no action, ${count("did not ask")} did not ask, ${count("ERROR")} errors. Pi's own checks stopped a call in ${stopped}.`);
process.exitCode = count("correct") === results.length ? 0 : 1;
