import http from 'node:http';
import { Party, assert, check, sleep, until } from './harness.mjs';
import { command, mic, speak, stt, voices } from './audio.mjs';

// A stand-in for the model: it opens every item with two sentences and cheers.
async function model() {
  const server = http.createServer(async (req, res) => {
    let body = '';
    for await (const chunk of req) body += chunk;
    if (!req.url.endsWith('/chat/completions')) return res.end('{"data":[]}');
    const open = /MOMENT: open/.test(JSON.stringify(JSON.parse(body).messages.at(-1)));
    const send = (delta, finish_reason = null) =>
      res.write('data: ' + JSON.stringify({ id: 'x', object: 'chat.completion.chunk', created: 1, model: 'm', choices: [{ index: 0, delta, finish_reason }] }) + '\n\n');
    res.writeHead(200, { 'Content-Type': 'text/event-stream' });
    send({ role: 'assistant', content: open ? 'Look at this sweet thing, friends! Who can smell it already?' : 'Hooray for candy!' });
    if (open) send({ tool_calls: [{ index: 0, id: 'c1', type: 'function', function: { name: 'start', arguments: '{}' } }] });
    send({}, open ? 'tool_calls' : 'stop');
    res.end('data: [DONE]\n\n');
  });
  await new Promise(ready => server.listen(0, '127.0.0.1', ready));
  return server;
}

export async function show() {
  const stop = command('Pedro, stop');
  const server = await model();
  const p = new Party('E', ['-voice', voices(), '-stt-url', stt, '-model-url', `http://127.0.0.1:${server.address().port}/v1`, '-model', 'm', '-pi']);
  await p.start();
  const { phone, tv } = p;
  try {
    await check('E Pedro opens the next item by himself', async () => {
      await phone.wait("state.pedro?.ready && state.pedro.show==='waiting'", 15000);
      await tv.evaluate("window.played=[];addEventListener('auction-clip',e=>played.push(e.detail.group))");
      await tv.tap(mic);
      await phone.wait("state.mic==='on'");
      await p.act('start');
      await p.act('bid', { player: 'stella', amount: 35 });
      await p.act('sold');
      const sold = performance.now();
      await phone.wait("state.lot?.number===2 && state.phase==='bidding'", 14000);
      console.log(`E item 2 was open ${Math.round(performance.now() - sold)} ms after the sale`);
      await tv.wait("played.filter(g=>g==='show').length>=3", 12000);
      assert.ok(!(await tv.evaluate("played.includes('intro') && played.lastIndexOf('intro')>played.indexOf('show')")), 'both introduced item 2');
    });
    await check('E The mic never hears Pedro', async () => {
      await tv.wait('!window.auctionSpeaking');
      await sleep(400);
      assert.equal(await tv.evaluate('captures.length'), 0, 'his voice opened a clip');
      assert.deepEqual(p.events().map(e => e.type), ['init', 'start', 'bid', 'sold', 'start']);
    });
    await check('E A shouted name still bids', async () => {
      await speak(tv, ['Samantha-bare-Tessa']);
      await phone.wait("state.high_bidder==='tessa'");
    });
    await check('E "Pedro, stop" gives the auction to the host', async () => {
      await until(() => tv.evaluate('!window.auctionSpeaking'), 'silence');
      await sleep(400);
      await speak(tv, [stop]);
      await phone.wait("state.pedro.show==='off' && state.paused", 7000);
      await phone.tap('#call-show');
      await phone.wait("state.pedro.show==='on' && !state.paused");
    });
  } finally {
    server.close();
  }
}
