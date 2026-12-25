import { createServer } from 'node:http';
import { once } from 'node:events';
import { execFileSync } from 'node:child_process';
import { Party, assert, check, until, sleep } from './harness.mjs';
import { mic, speak } from './audio.mjs';

export async function failure() {
  const hits = [];
  const dead = createServer(req => {
    hits.push(req.url);
    req.socket.destroy();
  });
  dead.listen(0, '127.0.0.1');
  await once(dead, 'listening');
  const url = 'http://127.0.0.1:' + dead.address().port;
  const p = new Party('C', ['-stt-url', url, '-model-url', url + '/v1', '-pi']);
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
    await tv.tap(mic);
    await phone.wait("state.mic==='on'");
    for (let i = 1; i <= 3; i++) {
      await speak(tv, ['Samantha-bare-Ben']);
      await until(
        () => hits.filter(x => x === '/v1/audio/transcriptions').length === i,
        'STT request ' + i
      );
    }
    await tv.wait('document.body.innerText.match(/retry|unavailable/i)');
    await advance();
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
    await p.act('bid', { player: 'ben', amount: 60 });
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
