// Launched by TestPhoneBrowser. Use Chromium's debugging pipe without opening
// a debugging port or installing browser automation dependencies.
import {spawn} from 'node:child_process';
import assert from 'node:assert/strict';
import {setTimeout as wait} from 'node:timers/promises';

const [source, dir] = process.argv.slice(2);
const chrome = spawn(process.env.CHROME_BIN, [
  // Keep test playback out of the live room microphone.
  '--mute-audio', '--headless', '--user-data-dir=' + dir + '/profile', '--remote-debugging-pipe',
  '--disable-background-networking', '--no-first-run'
], {stdio: ['ignore', 'ignore', 'ignore', 'pipe', 'pipe']});
const replies = new Map();
let id = 0, buf = '', sessionId;
chrome.stdio[4].setEncoding('utf8').on('data', chunk => {
  buf += chunk;
  while (buf.includes('\0')) {
    const i = buf.indexOf('\0');
    const msg = JSON.parse(buf.slice(0,i));
    buf = buf.slice(i+1);
    replies.get(msg.id)?.(msg);
    replies.delete(msg.id);
  }
});
async function call(method, params = {}) {
  const reply = new Promise(resolve => replies.set(++id, resolve));
  chrome.stdio[3].write(JSON.stringify({id, method, params, sessionId}) + '\0');
  const result = await reply;
  if (result.error) throw Error(result.error.message);
  return result.result;
}
async function evaluate(expression) {
  const r = await call('Runtime.evaluate', {expression, returnByValue:true, userGesture:true});
  if (r.exceptionDetails) throw Error(r.exceptionDetails.exception.description);
  return r.result.value;
}
async function until(expression) {
  for (let i = 0; i < 100; i++) {
    if (await evaluate(expression)) return;
    await wait(50);
  }
  throw Error('Timed out waiting for ' + expression);
}
const alarm = setTimeout(() => { chrome.kill(); throw Error('Browser timeout'); }, 20000);
try {
  const {targetId} = await call('Target.createTarget', {url:'about:blank'});
  sessionId = (await call('Target.attachToTarget', {targetId, flatten:true})).sessionId;
  await call('Emulation.setDeviceMetricsOverride', {width:390, height:844, deviceScaleFactor:1, mobile:true});
  await call('Network.enable');
  await call('Page.navigate', {url:source});
  await until('document.querySelector("a") !== null');
  const link = await evaluate('document.querySelector("a").href');
  const host = new URL('/host', link).href;
  const key = new URL(link).searchParams.get('key');
  await evaluate('document.querySelector("a").click()');
  await until('location.pathname === "/host" && !location.search && document.readyState === "complete"');
  const status = await evaluate('performance.getEntriesByType("navigation")[0].responseStatus');
  assert.equal(status, 200);
  const cookie = (await call('Network.getCookies')).cookies.find(c => c.name === 'candy_host');
  assert.equal(cookie.sameSite, 'Lax');
  assert.equal(cookie.httpOnly, true);
  const ready = 'document.getElementById("call-next")?.innerText === "Start Item 1"';
  await until(ready);
  for (const value of [link, key]) {
    await call('Network.clearBrowserCookies');
    await call('Page.navigate', {url:host});
    await until('document.querySelector("h1")?.innerText === "This phone is not signed in yet"');
    assert.equal(await evaluate('document.querySelector(".retry").href'), host);
    await evaluate('document.querySelector("#key").value=' + JSON.stringify(value) + ';document.querySelector("form").requestSubmit()');
    await until(ready);
    assert.equal(await evaluate('location.href'), host);
  }
  await evaluate('document.getElementById("call-next").click()');
  await until('document.getElementById("lot-number")?.innerText.startsWith("Item 1 of")');
  assert.doesNotMatch(await evaluate('document.body.innerText'), /\blots?\b/i);
  // A cross-site form cannot trade even a valid key for a fresh session.
  await call('Network.clearBrowserCookies');
  await call('Page.navigate', {url:source});
  await until('location.hostname === "localhost" && document.querySelector("a") !== null');
  await evaluate(`{
    const link = new URL(document.querySelector('a').href);
    const form = document.createElement('form');
    form.method = 'POST';
    form.action = link.origin + '/host';
    const input = document.createElement('input');
    input.name = 'key';
    input.value = link.searchParams.get('key');
    form.append(input);
    document.body.append(form);
    form.submit();
  }`);
  await until('location.pathname === "/host" && document.readyState === "complete"');
  assert.equal(await evaluate('performance.getEntriesByType("navigation")[0].responseStatus'), 403);
  assert.equal((await call('Network.getCookies')).cookies.length, 0);
  console.log('Cross-site link, cookie, recovery, Start Item 1 and cross-site POST refusal passed');
} finally {
  clearTimeout(alarm);
  chrome.kill();
}
