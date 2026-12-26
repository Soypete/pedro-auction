import { createServer } from 'node:http';
import { once } from 'node:events';
import { execFileSync } from 'node:child_process';
import { Party, assert, check, until, sleep } from './harness.mjs';

// A second of quiet noise in the TV page's format. The test sends it itself, so
// nothing here depends on the browser hearing speech.
function clip() {
  const samples = 16000, wav = Buffer.alloc(44 + samples * 2);
  wav.write('RIFF', 0);
  wav.writeUInt32LE(wav.length - 8, 4);
  wav.write('WAVEfmt ', 8);
  wav.writeUInt32LE(16, 16);
  wav.writeUInt16LE(1, 20);
  wav.writeUInt16LE(1, 22);
  wav.writeUInt32LE(16000, 24);
  wav.writeUInt32LE(32000, 28);
  wav.writeUInt16LE(2, 32);
  wav.writeUInt16LE(16, 34);
  wav.write('data', 36);
  wav.writeUInt32LE(samples * 2, 40);
  for (let i = 0; i < samples; i++) wav.writeInt16LE(((i * 7919) % 401) - 200, 44 + i * 2);
  return wav;
}

export async function failure() {
  const hits = [];
  const speech = '/v1/audio/transcriptions';
  let held = null; // a speech request that hangs until the test drops it
  const dead = createServer(req => {
    hits.push(req.url);
    if (req.url === speech) held = req.socket;
    else req.socket.destroy();
  });
  dead.listen(0, '127.0.0.1');
  await once(dead, 'listening');
  const url = 'http://127.0.0.1:' + dead.address().port;
  const p = new Party('C', ['-stt-url', url, '-model-url', url + '/v1', '-pi', '-show=false']);
  p.env = { MODEL_URL: url + '/v1' };
  await p.start();
  const { tv, phone } = p;
  let n = 0;
  async function advance() {
    const player = (await phone.state()).players[n].id;
    await p.act('bid', { player, amount: 20 + 5 * n++ });
    assert.equal((await p.sync()).high_bidder, player);
    assert.equal((await tv.state()).high_bidder, player);
  }
  await check('C Model connection dropped', async () => {
    await until(() => hits.includes('/v1/chat/completions'), 'Model request');
    await phone.tap('#call-next');
    await phone.wait("state.phase==='bidding'");
    await advance();
  });
  await check('C Missing voice cache', async () => {
    await sleep(600);
    assert.equal(await tv.evaluate('played.length'), 0);
    await advance();
  });
  await check('C Speech recognition dead', async () => {
    const send = (query, body) =>
      fetch(p.base + '/api/mic?' + query, {
        method: 'POST',
        headers: { Origin: p.base, 'X-Mic-Page': 'e2e', 'Content-Type': 'audio/wav' },
        body,
        signal: AbortSignal.timeout(8000)
      });
    assert.equal((await send('state=claim')).status, 204);
    await phone.wait("state.mic==='on'");
    const wav = clip();
    for (let i = 1; i <= 3; i++) {
      const id = (await send('state=start&seq=' + p.events().length)).headers.get('X-Mic-Clip');
      assert.ok(id, 'the app took no clip ' + i);
      const reply = send('clip=' + id, wav);
      await until(() => held, 'speech request ' + i);
      await advance(); // while the speech server hangs
      held.destroy();
      held = null;
      assert.equal((await reply).status, 503);
    }
    assert.equal(hits.filter(x => x === speech).length, 3);
    await phone.wait("state.mic==='unavailable'");
    await advance();
    await phone.wait("state.mic==='on'", 8000); // it tries again by itself
    await advance();
    assert.equal((await send('state=off')).status, 204);
  });
  await check('C Kill this auction’s Pi process', async () => {
    await phone.wait('state.pedro?.ready');
    const children = execFileSync('pgrep', ['-P', String(p.proc.pid)], { encoding: 'utf8' })
      .trim()
      .split('\n');
    assert.equal(children.length, 1);
    const pid = Number(children[0]);
    assert.ok(pid > 1);
    process.kill(pid, 'SIGKILL');
    await until(() => {
      try {
        process.kill(pid, 0);
        return false;
      } catch (e) {
        return e.code === 'ESRCH';
      }
    }, 'Pi exit');
    await advance();
  });
  await check('C Reload TV', async () => {
    const origin = await tv.evaluate('performance.timeOrigin');
    await tv.call('Page.reload');
    await until(
      () =>
        tv.evaluate('performance.timeOrigin>' + origin + ' && !!window.state?.lot').catch(() => false),
      'TV reload'
    );
    await advance();
  });
  await check('C Phone reconnect and bid', async () => {
    const network = offline =>
      phone.call('Network.emulateNetworkConditions', {
        offline,
        latency: 0,
        downloadThroughput: -1,
        uploadThroughput: -1
      });
    await network(true);
    await phone.wait("!$('conn-banner').classList.contains('hidden')");
    await sleep(1200);
    await p.act('bid', { player: 'ben', amount: 20 + 5 * n });
    await tv.wait("state.high_bidder==='ben'");
    assert.notEqual((await phone.state()).high_bidder, 'ben');
    await network(false);
    await phone.wait("state.high_bidder==='ben' && $('conn-banner').classList.contains('hidden')");
    await phone.tap('#grid .player');
    await phone.wait('state.high_bidder===state.players[0].id');
    await p.sync();
  });
  dead.close();
}
