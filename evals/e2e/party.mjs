import { Party, assert, check, kill, audit, until } from './harness.mjs';
import fs from 'node:fs';

export async function party() {
  const p = new Party('B');
  await p.start();
  const ids = (await p.sync()).players.map(x => x.id);
  assert.equal(ids.length, 29);
  await check('B First unsold item goes to back', async () => {
    await p.act('start');
    await p.phone.wait("state.phase==='ready' && state.upcoming.at(-1)===1", 36000);
  });
  for (let i = 1; i <= 28; i++) {
    const player = ids[i - 1],
      amount = i === 1 ? 120 : 60;
    await p.act('start');
    await p.act('bid', { player, amount, override: i === 1 });
    if (i === 12)
      await check('B Crash and resume live item', async () => {
        await kill(p.proc);
        await p.start();
        const s = await p.sync();
        assert.ok(s.paused && s.lot.number === 13 && s.high_bidder === player && s.high_bid === amount);
        await p.act('resume');
      });
    await p.act('sold');
    if (i === 1)
      await check('B Pool cash and settle', async () => {
        assert.equal((await p.sync()).shortfall, 20);
        await p.act('transfer', { from: ids.at(-1), player, amount: 20 });
        await p.act('settle');
      });
    const w = (await p.sync()).winners.at(-1);
    assert.deepEqual([w.lot, w.price, w.player], [i + 1, amount, player]);
    if (i % 5 === 0) {
      await p.act('payout');
      assert.equal((await p.sync()).phase, 'making_change');
      await p.act('continue');
    }
    if (i % 8 === 0) {
      await p.act('start');
      await p.act('bid', { player, amount: 25 });
      await p.act('sold');
      await p.act('steal', { lot: i / 8 + 1 });
      const stolen = (await p.sync()).winners[i / 8 - 1];
      assert.deepEqual(
        [stolen.stolen_from, stolen.player, stolen.stolen_for],
        [ids[i / 8 - 1], player, 25]
      );
    }
  }
  await check('B Second unsold becomes gift', async () => {
    await p.act('start');
    await p.phone.wait("state.phase==='gift'", 36000);
    await p.act('gift', { player: ids.at(-1) });
    const s = await p.sync();
    assert.ok(s.phase === 'trade' && s.winners.at(-1).gift && s.winners.at(-1).player === ids.at(-1));
  });
  await check('B $3600 each event, CSV/log/TV/phone', async () => {
    const events = p.events();
    for (const [type, n] of Object.entries({
      steal: 3,
      payout: 5,
      continue: 5,
      restart: 1,
      gift: 1,
      unsold: 2
    }))
      assert.equal(events.filter(e => e.type === type).length, n, type);
    await until(
      () =>
        fs
          .readFileSync(p.dir + '/events-history.csv', 'utf8')
          .trim()
          .split('\n').length ===
        events.length + 1,
      'CSV flush'
    );
    const room = await p.tv.state();
    assert.ok(!('players' in room || 'bank' in room));
    audit(p, await p.sync(), room);
  });
}
