import fs from 'node:fs';
import { Party, assert, check, sleep, until } from './harness.mjs';
import { mic, speak, command, stt } from './audio.mjs';

function lines(file) {
  return fs.existsSync(file)
    ? fs
        .readFileSync(file, 'utf8')
        .split('\n')
        .filter(Boolean)
    : [];
}

async function setup(id) {
  const url = process.env.MODEL_URL || 'http://127.0.0.1:8081/v1';
  const model = process.env.MODEL_NAME || 'qwen3.8-27b';
  const p = new Party(id, ['-voice', '', '-stt-url', stt, '-model-url', url, '-model', model, '-pi', '-show=false']);
  await p.start();
  await p.phone.wait('state.pedro?.ready && state.pedro.wake_word', 15000);
  await p.tv.tap(mic);
  await p.phone.wait("state.mic==='on'");
  await p.act('start');
  await p.act('bid', { player: 'stella', amount: 35 });
  await p.sync();
  return p;
}

function calls(p) {
  return lines(p.dir + '/pi.log').map(line => JSON.parse(line));
}

export async function pedro() {
  const chatter = command('Happy birthday');
  const wake = command('Pedro');
  const records = command('Read the items report and tell me who won item one.');
  const sale = command('Sell this item to the highest bidder.');
  const p = await setup('D');
  const { phone, tv } = p;
  const diagnostics = () => lines(p.dir + '/data/mic.log');

  await check('D Room chatter stays out of Pi', async () => {
    await speak(tv, [chatter]);
    await until(() => diagnostics().length, 'chatter transcribed');
    assert.match(diagnostics()[0], /no-name/);
    await sleep(1200);
    const s = await p.sync();
    assert.ok(
      !s.pedro.heard && !s.pedro.thinking && !s.pedro.listening && !s.pedro.card && !s.pedro.answer
    );
    assert.equal(calls(p).length, 0);
    assert.equal(s.event_seq, 3);
  });

  const confirmationFailure = await check('D Ask Pedro and hold money until Yes', async () => {
    await phone.tap('#call-pedro');
    await phone.wait('state.pedro.listening');
    await speak(tv, [sale]);
    await phone.wait('!!state.pedro.heard', 7000);
    await phone.wait("state.pedro.card && /Stella.*35/i.test($('pedro-says').innerText)", 17000);
    await sleep(800);
    const pending = await p.sync();
    const cash = s => s.players.find(x => x.id === 'stella').balance;
    assert.deepEqual([pending.event_seq, pending.completed, pending.pot, cash(pending)], [3, 0, 0, 100]);
    await phone.tap('#pedro-yes');
    await phone.wait('!state.pedro.card && state.completed===1');
    const s = await p.sync();
    assert.deepEqual([s.winners[0].player, s.winners[0].price, s.pot, cash(s)], ['stella', 35, 35, 65]);
    await phone.wait('!state.pedro.thinking', 13000);
    assert.ok(calls(p).some(c => c.tool === 'sold' && c.result === 'needs tap'));
  }).catch(error => error);
  await tv.tap(mic);
  await phone.wait("state.mic==='off'");

  // Fresh Pi conversation: no earlier answer or sale card can supply the winner.
  await check('D Wake word and answer from records', async () => {
    const p = await setup('D-records');
    const { phone, tv } = p;
    await p.act('sold');
    await p.act('start');
    await p.sync();
    const before = calls(p).length;
    await speak(tv, [wake]);
    await phone.wait('state.pedro.listening');
    await speak(tv, [records]);
    await phone.wait(
      "!state.pedro.thinking && /Stella/i.test(state.pedro.answer) && /Stella/i.test($('pedro-says').innerText)",
      18000
    );
    // The winners are in the state as well as in the report; either will do.
    assert.match((await phone.state()).pedro.answer, /35|thirty.five/i);
    assert.ok(calls(p).slice(before).every(c => c.tool.startsWith('read_')), 'a question changed something');
    assert.deepEqual(p.events().map(e => e.type), ['init', 'start', 'bid', 'sold', 'start']);
  });
  if (confirmationFailure) throw confirmationFailure;
}
