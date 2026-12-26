import { spawn, execFileSync } from 'node:child_process';
import { once } from 'node:events';
import fs from 'node:fs';
import path from 'node:path';
import os from 'node:os';
import assert from 'node:assert/strict';
import { setTimeout as sleep } from 'node:timers/promises';
export { assert, sleep };
export const root = path.resolve(import.meta.dirname, '../..');
export const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'candy-e2e-'));
const binary = path.join(tmp, 'app');
const children = new Set();
const rows = [];
export function launch(bin, args, options = {}) {
  const p = spawn(bin, args, { cwd: tmp, stdio: ['ignore', 'pipe', 'pipe'], ...options });
  children.add(p);
  p.on('exit', () => children.delete(p));
  p.stderr?.on('data', b => {
    p.errors = ((p.errors || '') + b).slice(-500);
  });
  return p;
}
export async function kill(child) {
  if (!children.has(child)) return;
  const gone = once(child, 'exit');
  child.kill('SIGKILL');
  await gone;
}
// Chrome keeps writing until it has gone, so its folder goes last.
const clean = () => fs.rmSync(tmp, { force: true, recursive: true, maxRetries: 20, retryDelay: 100 });
process.on('exit', () => {
  for (const p of children) p.kill('SIGKILL');
  clean();
});
for (const signal of ['SIGTERM', 'SIGINT']) process.on(signal, () => process.exit(1));

export async function finish() {
  console.log('Check                                           Result   Time');
  for (const [label, err, time] of rows) {
    console.log(
      label.padEnd(48) + (err ? 'FAIL' : 'pass').padEnd(9) + time + 's' + (err ? '  ' + err : '')
    );
  }
  await Promise.all([...children].map(kill));
  clean();
  process.exit(rows.some(r => r[1]) ? 1 : 0);
}
export async function check(label, fn) {
  const start = performance.now();
  let error = '';
  try {
    return await fn();
  } catch (e) {
    error = String(e.message || e)
      .replace(/key=[^ &]+/g, 'key=[redacted]')
      .replace(/\s+/g, ' ')
      .slice(0, 300);
    throw e;
  } finally {
    rows.push([label, error, ((performance.now() - start) / 1000).toFixed(1)]);
  }
}
export async function until(fn, label, ms = 6000) {
  const end = performance.now() + ms;
  do {
    const value = await fn();
    if (value) return value;
    await sleep(45);
  } while (performance.now() < end);
  throw Error('Timed out: ' + label);
}

let browser;
export async function build() {
  for (const [out, src] of [[binary, '.'], [tmp + '/audit', './evals/e2e']]) {
    execFileSync('go', ['build', '-o', out, src], { cwd: root, timeout: 30000 });
  }
  const chrome =
    process.env.CHROME_BIN || '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome';
  browser = launch(
    chrome,
    [
      '--headless',
      // Silence the physical output while keeping page playback and mic feedback live.
      '--mute-audio',
      '--enable-automation',
      '--disable-gpu',
      '--remote-debugging-pipe',
      '--no-first-run',
      '--disable-background-networking',
      '--disable-background-timer-throttling',
      '--disable-renderer-backgrounding',
      '--disable-backgrounding-occluded-windows',
      '--autoplay-policy=no-user-gesture-required',
      '--use-fake-ui-for-media-stream',
      '--use-fake-device-for-media-stream',
      '--disable-features=AudioServiceSandbox,AudioServiceOutOfProcess',
      '--no-proxy-server',
      '--user-data-dir=' + tmp + '/chrome'
    ],
    { stdio: ['ignore', 'ignore', 'pipe', 'pipe', 'pipe'] }
  );
  let buffer = '';
  browser.stdio[4].setEncoding('utf8').on('data', chunk => {
    buffer += chunk;
    while (buffer.includes('\0')) {
      const i = buffer.indexOf('\0');
      const msg = JSON.parse(buffer.slice(0, i));
      buffer = buffer.slice(i + 1);
      replies.get(msg.id)?.(msg);
      replies.delete(msg.id);
    }
  });
  const command = await cdp('Browser.getBrowserCommandLine');
  assert.ok(command.arguments.includes('--mute-audio'), 'Chrome must be muted before opening the TV');
}
let serial = 0;
const replies = new Map();
async function cdp(method, params = {}, sessionId) {
  const id = ++serial;
  const response = new Promise(resolve => replies.set(id, resolve));
  browser.stdio[3].write(JSON.stringify({ id, method, params, sessionId }) + '\0');
  const msg = await response;
  if (msg.error) throw Error(method + ' ' + msg.error.message);
  return msg.result;
}
async function page(url, phone) {
  // Separate cookie jars: every test process has a different host key.
  const { browserContextId } = await cdp('Target.createBrowserContext');
  const { targetId } = await cdp('Target.createTarget', { url: 'about:blank', browserContextId });
  const { sessionId } = await cdp('Target.attachToTarget', { targetId, flatten: true });
  const call = (method, params) => cdp(method, params, sessionId);
  const evaluate = async expression => {
    const r = await call('Runtime.evaluate', {
      expression,
      returnByValue: true,
      awaitPromise: true,
      userGesture: true
    });
    if (r.exceptionDetails)
      throw Error(r.exceptionDetails.exception?.description || r.exceptionDetails.text);
    return r.result.value;
  };
  const wait = (expr, ms) => until(() => evaluate(expr), expr, ms);
  await call('Emulation.setDeviceMetricsOverride', {
    width: phone ? 390 : 1600,
    height: phone ? 844 : 900,
    deviceScaleFactor: 1,
    mobile: phone
  });
  await call('Page.enable');
  if (!phone)
    await call('Page.addScriptToEvaluateOnNewDocument', {
      source: fs.readFileSync(import.meta.dirname + '/input.js', 'utf8')
    });
  await call('Page.navigate', { url });
  await wait('window.state?.phase');
  if (phone) {
    await call('Network.enable');
    const cookies = (await call('Network.getCookies')).cookies;
    assert.ok(cookies.some(c => c.name === 'candy_host' && c.httpOnly), 'key link did not set cookie');
    assert.equal(await evaluate('location.search'), '');
  }
  async function tap(selector) {
    const pos = await until(
      () =>
        evaluate(`(()=>{
      const b=document.querySelector(${JSON.stringify(selector)});
      if(!b||b.disabled||!b.getClientRects().length)return null;
      b.scrollIntoView({block:'center'});
      const r=b.getBoundingClientRect();
      const x=r.x+r.width/2,y=r.y+r.height/2;
      return b.contains(document.elementFromPoint(x,y))?{x,y}:null;
    })()`),
      'tappable ' + selector
    );
    for (const type of ['mousePressed', 'mouseReleased'])
      await call('Input.dispatchMouseEvent', { type, ...pos, button: 'left', clickCount: 1 });
  }
  return { call, evaluate, wait, tap, state: () => evaluate('state') };
}

export class Party {
  constructor(id, flags = []) {
    this.dir = tmp + '/' + id;
    fs.mkdirSync(this.dir);
    this.flags = flags;
    if (flags.includes('-pi')) {
      for (const d of ['scripts', 'pi']) fs.symlinkSync(root + '/' + d, this.dir + '/' + d);
    }
    this.log = this.dir + '/events.jsonl';
  }
  async start() {
    const p = (this.proc = launch(
      binary,
      [
        '-addr',
        '127.0.0.1:' + (this.port || 0),
        '-phone',
        '-log',
        this.log,
        '-prizes',
        root + '/prizes.csv',
        '-players',
        root + '/players.csv',
        '-voice',
        this.dir + '/missing',
        ...this.flags
      ],
      {
        cwd: this.dir,
        env: {
          ...process.env,
          AUCTION_PI_HOME: this.dir + '/agent',
          ...this.env
        }
      }
    ));
    let output = '';
    p.stdout.on('data', b => (output += b));
    const match = await until(() => {
      if (!children.has(p)) throw Error(p.errors || 'app exited');
      return output.match(/Host: http:\/\/127.0.0.1:(\d+)/);
    }, 'app startup');
    this.port = Number(match[1]);
    assert.ok(this.port > 1024 && ![8080, 9931].includes(this.port));
    this.base = 'http://127.0.0.1:' + this.port;
    if (!this.phone) {
      // Use the real non-loopback link printed by this disposable app.
      const link = await until(
        () => output.match(/http:\/\/(?!127\.)[\d.]+:\d+\/host\?key=[\w-]+/)?.[0],
        'private network address for phone'
      );
      [this.phone, this.tv] = await Promise.all([page(link, true), page(this.base + '/room', false)]);
    }
  }
  async act(action, fields = {}) {
    const r = await fetch(this.base + '/api/host/action', {
      method: 'POST',
      headers: { Origin: this.base, 'Content-Type': 'application/json' },
      body: JSON.stringify({ action, ...fields }),
      signal: AbortSignal.timeout(3000)
    });
    const reply = await r.json();
    assert.ok(r.ok && reply.ok, action + ': ' + reply.message);
  }
  events() {
    return fs
      .readFileSync(this.log, 'utf8')
      .trim()
      .split('\n')
      .map(s => JSON.parse(s));
  }
  async sync() {
    const n = this.events().length;
    await Promise.all([this.phone, this.tv].map(p => p.wait('state.event_seq===' + n)));
    return this.phone.state();
  }
}

export function audit(p, phone, room) {
  execFileSync(tmp + '/audit', [p.log], {
    input: JSON.stringify({ phone, room }),
    stdio: ['pipe', 'pipe', 'pipe']
  });
}
