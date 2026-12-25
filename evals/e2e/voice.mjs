import fs from 'node:fs';
import { Party, check, sleep, assert } from './harness.mjs';
import { mic, stt, voices, command, speak } from './audio.mjs';

export async function voice() {
  const p = new Party('A', ['-voice', voices(), '-stt-url', stt]);
  const start = command('Start'),
    next = command('Next');
  await p.start();
  const { phone, tv } = p;
  const tessa = 'Samantha-bare-Tessa',
    marcus = 'Daniel-bare-Marcus',
    stella = 'Samantha-bare-Stella';
  await check('A Spoken start', async () => {
    await tv.tap(mic);
    await phone.wait("state.mic==='on' && state.voice_bids");
    await tv.wait("document.body.innerText.includes('Say start')");
    await tv.wait('prompts.length>0', 11000);
    await tv.wait('!window.auctionSpeaking');
    await sleep(1600);
    assert.equal(p.events().length, 1, 'prompt issued a command');
    assert.equal(await tv.evaluate('captures.length'), 0, 'prompt opened a clip');
    await speak(tv, [start]);
    await phone.wait('state.lot?.number===1');
  });
  for (const [clip, id, price] of [[tessa, 'tessa', 20], [marcus, 'marcus', 25]]) {
    await check('A Voice bid ' + id, async () => {
      await speak(tv, [clip]);
      await phone.wait('state.high_bidder==="' + id + '" && state.high_bid===' + price);
    });
  }
  await check('A Leader repeat and tie', async () => {
    await speak(tv, [marcus]);
    await tv.wait("document.body.innerText.includes('Heard Marcus')");
    await speak(tv, [tessa, marcus]);
    await phone.wait(
      "heard?.players.includes('tessa') && heard.players.includes('marcus') && document.querySelectorAll('.accept-btn').length===2"
    );
    assert.equal((await p.sync()).high_bid, 25);
  });
  await check('A Before zero counts, after zero ignored', async () => {
    await tv.wait("state.phase==='going_twice'", 36000);
    const zero = (await tv.state()).deadline_ms;
    await speak(tv, [stella], zero - 420);
    try {
      await phone.wait("state.high_bidder==='stella' && state.high_bid===30");
    } catch (e) {
      const log = p.dir + '/data/mic.log';
      const line = fs.existsSync(log) ? fs.readFileSync(log, 'utf8').trim().split('\n').at(-1) : 'no clips';
      throw Error(e.message + ' (last mic diagnostic: ' + line + ')');
    }
    const capture = await tv.evaluate('captures.at(-1).time');
    assert.ok(
      capture < zero && capture > zero - 1000 && p.events().at(-1).time_ms > zero,
      'bid must straddle zero'
    );
    await phone.wait('state.completed===1', 18000);
    await speak(tv, [tessa], Date.now() + 50);
    await sleep(1800);
    const s = await p.sync();
    assert.deepEqual([s.winners[0].player, s.winners[0].price, s.phase], ['stella', 30, 'ready']);
  });
  await check('A Next and phone Undo', async () => {
    await tv.wait("document.body.innerText.includes('Say start')", 12000);
    await speak(tv, [next]);
    await phone.wait('state.lot?.number===2');
    await speak(tv, [tessa]);
    await phone.wait("state.high_bidder==='tessa'");
    await phone.tap('#call-undo');
    await phone.wait('state.paused && !state.high_bidder');
    await phone.tap('#call-pause');
    await phone.wait('!state.paused');
  });
  await check('A Names fallback, mic off mid-item', async () => {
    await phone.tap('#btn-names');
    await phone.tap('#grid .player');
    await phone.wait('state.high_bidder===state.players[0].id');
    await tv.tap(mic);
    await phone.wait("state.mic==='off'");
    await speak(tv, [marcus]);
    await sleep(2000);
    assert.equal((await p.sync()).high_bidder, (await phone.state()).players[0].id);
  });
  await check('A Auctioneer playback cannot bid or start', async () => {
    assert.ok(await tv.evaluate('played.length>1 && captures.every(c=>!c.echo)'));
    const events = p.events();
    assert.deepEqual(events.filter(e => e.type === 'bid' && e.voice).map(e => e.player), [
      'tessa',
      'marcus',
      'stella',
      'tessa'
    ]);
    assert.equal(events.filter(e => e.type === 'start' && e.voice).length, 2);
    assert.equal(events.filter(e => e.type === 'bid').length, 5);
  });
}
