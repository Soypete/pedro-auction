// Run with node --test scripts/mic_test.js. No browser or microphone needed.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const vm = require('node:vm');
const fs = require('node:fs');
const path = require('node:path');

test('TV mic reports idle, playback, checking and temporary results', async () => {
  const window = new EventTarget();
  const room = window.auctionRoomStream = new EventTarget();
  const label = {}, meter = {style:{},setAttribute(){}};
  const button = {style: {}, setAttribute() {},append() {}};
  const elements = [button,label,meter];
  const timers = new Map();
  let node, finish;
  const urls = [];
  const page = {
    window, location: {hostname: '127.0.0.1', search: ''}, URLSearchParams,
    document: {createElement: () => elements.shift(), body: {appendChild() {}}},
    AbortController, AbortSignal, Event, crypto:require('node:crypto').webcrypto,
    setTimeout(fn, ms) { timers.set(ms, fn); return ms; },
    clearTimeout(ms) { timers.delete(ms); },
    setInterval() {}, clearInterval() {},
    fetch: async (url, options) => options?.body
      ? urls.push(url) && new Promise(resolve => { finish = result => resolve({ok: true, headers: new Headers({'X-Mic-Result': result})}); })
      : {ok: true, headers:new Headers({'X-Mic-Clip':'7'})},
    navigator: {mediaDevices: {getUserMedia: async () => ({getAudioTracks: () => [{}], getTracks: () => []})}},
    AudioContext: class {
      audioWorklet = {addModule() {}};
      resume() {}
      close() {}
      createMediaStreamSource() { return {connect: dest => dest}; }
    },
    AudioWorkletNode: class {
      constructor() { node = this; }
      port = {postMessage: data => { this.state = data; }};
      connect() {}
      disconnect() {}
    }
  };
  vm.runInNewContext(fs.readFileSync(path.join(__dirname, '../web/static/mic.js'), 'utf8'), page);
  await new Promise(setImmediate);
  const phase = phase => room.dispatchEvent(Object.assign(new Event('message'), {data: JSON.stringify({phase})}));
  const status = text => assert.equal(label.textContent, text);
  status('Mic off · tap to enable');
  phase('ready');
  await button.onclick();
  status('Mic on · tap Next to start');
  assert.equal(node.state.enabled, false);
  node.port.onmessage({data:{level:.35}});
  assert.match(meter.style.background,/35%/);
  phase('bidding');
  status('Mic on · listening');
  window.auctionSpeaking = true;
  window.dispatchEvent(new Event('auction-speaking'));
  status('Mic on · auctioneer talking');
  window.auctionSpeaking = false;
  window.dispatchEvent(new Event('auction-speaking'));
  timers.get(300)();
  status('Mic on · listening');
  for (const [result, label] of [['penelope','Heard Penelope'], ['no-name','No name in that'], ['zelda,beatrix','Heard Zelda, Beatrix']]) {
    node.port.onmessage({data:{...node.state, start:true}});
    const sent = node.port.onmessage({data: {...node.state, samples: new Float32Array(320)}});
    status('Mic on · checking');
    await new Promise(setImmediate);
    finish(result);
    await sent;
    status(label);
    timers.get(3000)();
    status('Mic on · listening');
  }
  // A phrase for Pedro says how long ago it began.
  room.dispatchEvent(Object.assign(new Event('pedro'), {data: JSON.stringify({listening: true})}));
  node.port.onmessage({data:{...node.state, start:true}});
  await new Promise(done => setTimeout(done, 40));
  const asked = node.port.onmessage({data: {...node.state, samples: new Float32Array(320)}});
  await new Promise(setImmediate);
  const ago = Number(new URL(urls.at(-1), 'http://tv').searchParams.get('ago'));
  assert.ok(urls.at(-1).includes('?pedro=1') && ago >= 39 && ago < 5000, urls.at(-1));
  finish('no-name');
  await asked;
  room.dispatchEvent(Object.assign(new Event('pedro'), {data: JSON.stringify({listening: false})}));
  phase('ready');
  status('Mic on · tap Next to start');
  await button.onclick();
  status('Mic off');
});

test('playback releases the gate on end, failure, interruption, mute and timeout', async () => {
  const window = new EventTarget();
  const room = window.auctionRoomStream = new EventTarget();
  const timers = new Map();
  let audio, fail = false;
  const page = {
    window, Event, URLSearchParams, location: {search: ''},
    document: {getElementById: () => new EventTarget()},
    setTimeout(fn, ms) { timers.set(ms, fn); return ms; },
    clearTimeout(ms) { timers.delete(ms); },
    Audio: class {
      constructor() { audio = this; }
      play() { return fail ? Promise.reject(Error()) : Promise.resolve(); }
      pause() {}
      removeAttribute() {}
      load() {}
    }
  };
  vm.runInNewContext(fs.readFileSync(path.join(__dirname, '../web/static/voice.js'), 'utf8'), page);
  const emit = (kind, data) => room.dispatchEvent(Object.assign(new Event(kind), {data:JSON.stringify(data)}));
  let seq = 0;
  function play() {
    emit('voice',{id:++seq * 16, group:'bid', urls:['clip.wav']});
    assert.equal(window.auctionSpeaking,true);
    audio.duration = 1.25;
    audio.onloadedmetadata();
    assert.ok(timers.has(3250));
  }
  for (const finish of [() => audio.onended(), () => audio.onerror(),
      () => emit('message',{event_seq:++seq}), () => timers.get(3250)(),
      () => emit('message',{muted:true})]) {
    play();
    finish();
    assert.equal(window.auctionSpeaking,false);
    assert.equal(timers.size,0);
  }
  emit('message',{muted:false});
  fail = true;
  play();
  await new Promise(setImmediate);
  assert.equal(window.auctionSpeaking,false);
});

test('detector follows a louder room and keeps phrase edges, with silent gating', () => {
  let Detector;
  const clips = [];
  const page = {
    AudioWorkletProcessor: class { port = {postMessage: msg => clips.push(msg.samples)}; },
    registerProcessor: (_,cls) => { Detector = cls; }
  };
  vm.runInNewContext(fs.readFileSync(path.join(__dirname, '../web/static/mic.js'), 'utf8'), page);
  const d = new Detector();
  const gate = enabled => d.port.onmessage({data:{enabled}});
  const frames = (n, db) => {
    const input = new Float32Array(320).fill(10 ** (db/20));
    while (n--) d.process([[input]]);
  };
  gate(true);
  frames(100,-70);
  frames(10,-50);
  frames(23,-70);
  assert.equal(clips.shift().length,(13+10+10)*320);
  frames(500,-38);
  assert.equal(clips.length,0);
  assert.ok(d.floor > -42);
  frames(12,-25);
  frames(23,-38);
  assert.equal(clips.length,1);
  gate(false);
  frames(8,-20);
  frames(40,-65);
  assert.equal(clips.length,1);
  gate(true);
  frames(100,-70);
  for(let i=0;i<150;i++) frames(1,i%2 ? -20 : -30);
  assert.equal(clips.at(-1).length,48000);
});

test('a shout over conversation gets its own ticket, short edges and a quiet-room reset', async () => {
  const {worklet} = await import('../evals/mic/worklet.mjs');
  const {Detector} = worklet(fs.readFileSync(path.join(__dirname,'../web/static/mic.js'),'utf8'));
  const detector = new Detector();
  const events = [];
  detector.port.postMessage = e => events.push(e);
  detector.port.onmessage({data:{enabled:true,notify:true,generation:3}});
  function frames(n, db) {
    const frame = new Float32Array(320).fill(10**(db/20));
    for (let i=0; i<n; i++) detector.process([[frame]]);
  }
  function chat(n) {
    for (let i=0; i<n; i++) frames(1, [-37,-36,-38,-40,-39,-52,-35][i%7]);
  }
  const trace = () => events.map(e => e.start ? 'start' : e.cancel ? 'cancel' : 'clip');
  frames(25,-70);
  chat(200);
  assert.deepEqual(trace(),['start','cancel']);
  frames(9,-27);
  chat(11);
  assert.deepEqual(trace(),['start','cancel','start']);
  frames(1,-39);
  assert.equal(events[3].samples.length, (6+9+3)*320);
  assert.ok(events.every(e => e.generation === 3));

  // A long raised sentence should neither hold a ticket indefinitely
  // nor trigger another clip on the final word.
  chat(100);
  frames(82,-25);
  chat(30);
  assert.deepEqual(trace().slice(4),['start','cancel']);
  frames(100,-70);
  frames(10,-50);
  frames(23,-70);
  assert.deepEqual(trace().slice(6),['start','clip']);
  assert.equal(events.at(-1).samples.length,(13+10+10)*320);
});

test('Ask Pedro hears a long sentence that would otherwise be room chatter', async () => {
  const {worklet} = await import('../evals/mic/worklet.mjs');
  const {Detector} = worklet(fs.readFileSync(path.join(__dirname,'../web/static/mic.js'),'utf8'));
  function clips(asking) {
    const detector = new Detector();
    const got = [];
    detector.port.postMessage = e => { if (e.samples) got.push(e.samples.length/320); };
    detector.port.onmessage({data:{enabled:true,notify:true,asking,generation:1}});
    function frames(n, db) {
      const frame = new Float32Array(320).fill(10**(db/20));
      for (let i=0; i<n; i++) detector.process([[frame]]);
    }
    frames(25,-70);
    for (let i=0; i<250; i++) frames(1, [-37,-36,-38,-40,-39,-52,-35][i%7]); // five seconds
    frames(40,-70);
    return got;
  }
  assert.deepEqual(clips(false), []);
  assert.deepEqual(clips(true), [250+10+10]);
});

test('one sentence in a quiet room is sent on its first ticket, not taken for chatter', async () => {
  const {worklet} = await import('../evals/mic/worklet.mjs');
  const {Detector} = worklet(fs.readFileSync(path.join(__dirname,'../web/static/mic.js'),'utf8'));
  const detector = new Detector();
  const events = [];
  detector.port.postMessage = e => events.push(e.start ? 'start' : e.cancel ? 'cancel' : e.samples.length/320);
  detector.port.onmessage({data:{enabled:true,notify:true,generation:1}});
  function frames(n, db) {
    const frame = new Float32Array(320).fill(10**(db/20));
    for (let i=0; i<n; i++) detector.process([[frame]]);
  }
  frames(25,-70);
  for (let i=0; i<100; i++) frames(1, [-37,-36,-38,-40,-39,-52,-35][i%7]); // two seconds
  frames(40,-70);
  assert.deepEqual(events, ['start', 13+100+10]);
});
