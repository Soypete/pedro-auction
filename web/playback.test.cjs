const {test} = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const vm = require('node:vm');

function browser() {
  const window = new EventTarget();
  const button = new EventTarget();
  const stream = window.auctionRoomStream = new EventTarget();
  const document = {
    getElementById: () => button,
    createElement: tag => tag === 'button' ? Object.assign(button, {
      style: {}, setAttribute() {}, append(label) { this.label = label; }
    }) : {style:{}, setAttribute() {}},
    body: {appendChild() {}}
  };
  const location = {hostname: '127.0.0.1', search: ''};
  function load(file, mocks) {
    const js = readFileSync(__dirname + '/static/' + file + '.js', 'utf8');
    vm.runInNewContext(js, {crypto:require("node:crypto").webcrypto, window, document, location, URLSearchParams, Event, setTimeout, clearTimeout, ...mocks});
  }
  const send = (type, data) => stream.dispatchEvent(Object.assign(new Event(type), {data: JSON.stringify(data)}));
  return {window, button, load, send};
}

function room() {
  const {window, load, send} = browser();
  let audio;
  class Audio {
    constructor() { audio = this; }
    play() { return Promise.resolve(); }
    pause() {}
    load() {}
    removeAttribute() { this.src = ''; }
  }
  load('voice', {Audio});
  const state = event_seq => send('message', {event_seq});
  const clip = (id, group, ...urls) => send('voice', {id, group, urls});
  return {window, audio, clip, state, send, hush: () => send('hush', {})};
}

test('bid, call and sale cut lower priorities without replaying stale amounts', () => {
  for (const group of ['intro', 'welcome', 'payout', 'steal', 'banter']) {
    const {audio, clip, window} = room();
    clip(16, group, 'first');
    const stale = audio.onended;
    clip(32, 'bid', 'name', 'amount');
    assert.equal(audio.src, 'name');
    stale();
    assert.equal(audio.src, 'name');
    clip(48, 'call', 'once');
    assert.equal(audio.src, 'once');
    clip(64, 'sold', 'sold');
    assert.equal(audio.src, 'sold');
    clip(65, 'payout', 'payout');
    clip(80, 'bid', 'old');
    clip(96, 'bid', 'new');
    assert.equal(audio.src, 'sold');
    audio.onended();
    assert.equal(audio.src, 'new');
    audio.onended();
    assert.equal(window.auctionSpeaking, false);
  }
});

test('the next start cuts welcome, plays just the intro and rejects delayed clips', () => {
  const {audio, clip, state} = room();
  clip(16, 'welcome', 'hello');
  state(2);
  clip(32, 'intro', 'item', 'extra');
  clip(33, 'other', 'late');
  assert.equal(audio.src, 'item');
  audio.onended();
  assert.equal(audio.src, '');
  state(4);
  clip(48, 'bid', 'stale');
  assert.equal(audio.src, '');
});

test("Pedro's lines wait for the call, end with the next event and stop when told", () => {
  const {window, audio, clip, state, hush} = room();
  state(1);
  clip(16, 'bid', 'name', 'amount');
  clip(16, 'show', 'line');
  clip(16, 'show', 'second');
  assert.equal(audio.src, 'name');
  audio.onended();
  audio.onended();
  assert.equal(audio.src, 'line');
  audio.onended();
  assert.equal(audio.src, 'second');
  clip(32, 'bid', 'newer');
  assert.equal(audio.src, 'newer'); // a bidder cuts him off
  clip(16, 'show', 'stale');
  audio.onended();
  assert.equal(audio.src, '');
  window.auctionCapturing = true;
  clip(32, 'chat', 'over a bidder');
  assert.equal(audio.src, '');
  window.auctionCapturing = false;
  clip(32, 'chat', 'chat');
  assert.equal(audio.src, 'chat');
  clip(32, 'show', 'next');
  hush();
  assert.equal(audio.src, '');
  assert.equal(window.auctionSpeaking, false);
});

test('a line ends with its moment, and the call before it plays on', () => {
  const {window, audio, send} = room();
  const state = (event_seq, moment) => send('message', {event_seq, moment});
  const line = (id, group, moment, url) => send('voice', {id, group, moment, urls: [url]});
  state(3, 3);
  send('voice', {id: 48, group: 'bid', urls: ['name', 'forty']});
  line(48, 'chat', 3, 'who gives 45');
  state(3, 4); // the host asks for more
  assert.equal(audio.src, 'name');
  audio.onended();
  assert.equal(audio.src, 'forty');
  audio.onended();
  assert.equal(audio.src, '');
  line(48, 'chat', 3, 'late 45');
  assert.equal(audio.src, '');
  for (const group of ['chat', 'show', 'banter']) {
    line(48 + 6, group, 4, 'who gives 50');
    assert.equal(audio.src, 'who gives 50');
    state(3, 5);
    assert.equal(audio.src, '');
    assert.equal(window.auctionSpeaking, false);
    state(3, 4);
    send('error', {}); // a new connection starts afresh
    state(3, 4);
  }
  line(48, 'chat', 4, 'who gives 50');
  state(3, 4); // nothing has changed
  assert.equal(audio.src, 'who gives 50');
  state(4, 5); // a bid
  assert.equal(audio.src, '');
});

test('three consecutive mic failures pause for five seconds, manual off cancels retry', async () => {
  const {window, button, load} = browser();
  window.auctionRoomState = {phase:'bidding'};
  const timers = new Map();
  let port, gate, success = false;
  class AudioContext {
    audioWorklet = {addModule() {}};
    resume() {}
    close() {}
    createMediaStreamSource() { return {connect() {return {connect() {}};}}; }
  }
  class AudioWorkletNode {
    constructor() { port = this.port = {postMessage(value) {gate = value;}}; }
    disconnect() {}
  }
  const media = {getAudioTracks: () => [{}], getTracks: () => []};
  load('mic', {
    AudioContext, AudioWorkletNode, AbortController, AbortSignal,
    navigator: {mediaDevices:{getUserMedia: async () => media}},
    fetch: async (_, opts) => ({ok: !opts?.body || success, headers: {get: key => key === 'X-Mic-Clip' ? '1' : null}}),
    setTimeout(fn, delay) {timers.set(fn, delay); return fn;},
    clearTimeout(fn) {timers.delete(fn);},
    setInterval() {}, clearInterval() {}
  });
  await new Promise(setImmediate);
  await button.onclick();
  const phrase = () => {
    port.onmessage({data:{generation:gate.generation, start:true}});
    return port.onmessage({data:{generation:gate.generation, samples:new Float32Array(320)}});
  };
  await phrase();
  await phrase();
  success = true;
  await phrase();
  success = false;
  for (const manual of [false, true]) {
    await phrase();
    await phrase();
    assert.equal(gate.enabled, true);
    await phrase();
    assert.equal(gate.enabled, false);
    assert.deepEqual([...timers.values()], [5000]);
    if (manual) {
      await button.onclick();
      assert.equal(timers.size, 0);
      assert.equal(button.label.textContent, 'Mic off');
    } else {
      const [retry] = timers.keys();
      timers.delete(retry);
      await retry();
      assert.equal(gate.enabled, true);
    }
  }
});

test('prompts lose to taps, speech, all auction clips and active recordings', () => {
  for (const event of ['pointerdown', 'auction-speech-start', 'bid', 'sold', 'call', 'banter']) {
    const {audio, clip, state, window} = room();
    state(4);
    clip(67, 'prompt', 'say next');
    assert.equal(audio.src, 'say next');
    if (event === 'pointerdown' || event === 'auction-speech-start') {
      window.dispatchEvent(new Event(event));
      assert.equal(window.auctionSpeaking, false);
    } else {
      clip(68, event, event);
      assert.equal(audio.src, event);
      audio.onended();
    }
    window.auctionCapturing = true;
    clip(67, 'prompt', 'say start');
    assert.equal(audio.src, '');
  }
});

test('prompt audio never registers speech or uploads a command, gate reopens after 240ms', async () => {
  const {window, button, send, load} = browser();
  const timers = new Map(), requests = [];
  const clock = {
    setTimeout(fn, ms) {timers.set(ms, fn); return ms;},
    clearTimeout(ms) {timers.delete(ms);},
    setInterval() {}, clearInterval() {}
  };
  let audio, gate, detector, Detector;
  class Audio {
    constructor() {audio = this;}
    play() {return Promise.resolve();}
    pause() {}
    load() {}
    removeAttribute() {}
  }
  load('mic', {AudioWorkletProcessor:class {port = {};}, registerProcessor(_, cls) {Detector = cls;}});
  class AudioWorkletNode {
    constructor() {
      detector = new Detector();
      detector.port.postMessage = data => this.port.onmessage({data});
    }
    port = {postMessage(data) {gate = data; detector.port.onmessage({data});}};
    connect() {}
  }
  class AudioContext {
    audioWorklet = {addModule() {}};
    resume() {}
    createMediaStreamSource() {return {connect: dest => dest};}
  }
  load('voice', {...clock,Audio});
  load('mic', {...clock,AudioContext,AudioWorkletNode,AbortSignal,AbortController,
    fetch: async (url, opts) => {
      requests.push(url);
      return {ok:true, headers:new Headers({'X-Mic-Clip':'7'})};
    },
    navigator:{mediaDevices:{getUserMedia:async () => ({getAudioTracks:()=>[{}]})}}
  });
  await new Promise(setImmediate);
  send('message',{event_seq:2,phase:'ready',voice_ready:true});
  await button.onclick();
  assert.match(button.label.textContent,/Say start/);
  const frames = (n,level) => {
    for(let i=0;i<n;i++) detector.process([[new Float32Array(320).fill(i%2 ? level : level/2)]]);
  };
  for (const word of ['start','next']) {
    send('voice',{id:35,group:'prompt',urls:[word]});
    assert.equal(gate.enabled,false);
    frames(80,0.04);
    frames(30,0);
    audio.onended();
    frames(10,0.04);
    assert.equal(gate.enabled,false);
    timers.get(240)();
    assert.equal(gate.enabled,true);
    frames(30,0);
    assert.equal(requests.some(r => r.includes('state=start') || r.includes('?clip=')),false);
  }
  send('voice',{id:35,group:'prompt',urls:['next']});
  frames(2,0.4);
  assert.equal(window.auctionSpeaking,false);
  timers.get(240)();
  frames(8,0.05);
  assert.ok(requests.includes('/api/mic?state=start&seq=2'));
  frames(24,0);
  await new Promise(setImmediate);
  assert.ok(requests.includes('/api/mic?clip=7'));
});

test('latest mic click shuts down the other track and restart needs a tap', async () => {
  let owner;
  const channels = [];
  class BroadcastChannel {
    constructor() { channels.push(this); }
    postMessage() { for (const channel of channels) if (channel !== this) channel.onmessage(); }
  }
  class AudioContext {
    audioWorklet = {addModule() {}};
    resume() {}
    close() {}
    createMediaStreamSource() { return {connect: node => node}; }
  }
  class AudioWorkletNode {
    port = {postMessage() {}};
    connect() {}
    disconnect() {}
  }
  function tab() {
    const page = browser();
    const track = {stop() {page.stops++;}};
    page.stops = 0;
    const media = {getAudioTracks: () => [track], getTracks: () => [track]};
    page.load('mic', {
      AudioContext, AudioWorkletNode, BroadcastChannel, AbortSignal,
      navigator:{mediaDevices:{getUserMedia:async () => media}},
      setInterval(fn) { page.beat = fn; return 1; }, clearInterval() {},
      async fetch(url, opts) {
        const id = opts.headers['X-Mic-Page'];
        page.id ??= id;
        assert.equal(id, page.id);
        if (url.endsWith('state=claim')) owner = id;
        if (opts.method && owner !== id) return {ok:false,status:owner ? 409 : 410};
        if (url.endsWith('state=off')) owner = null;
        return {ok:true,status:204};
      }
    });
    return page;
  }
  const a = tab(), b = tab();
  await new Promise(setImmediate);
  assert.ok(a.id && b.id && a.id !== b.id);
  await a.button.onclick();
  await b.button.onclick();
  await new Promise(setImmediate);
  assert.equal(a.stops, 1);
  assert.equal(a.button.label.textContent, 'Mic on in another tab');
  assert.equal(owner, b.id);
  await a.button.onclick();
  await new Promise(setImmediate);
  assert.equal(b.stops, 1);
  assert.equal(owner, a.id);
  owner = null;
  a.beat();
  await new Promise(setImmediate);
  assert.equal(a.stops, 2);
  assert.match(a.button.label.textContent, /tap to enable/);
  await b.button.onclick();
  b.window.dispatchEvent(new Event('pagehide'));
  assert.equal(owner, null);
});

test('room reconnect reloads once per changed build and asks render synchronously', () => {
  const {window, load, send} = browser();
  let reloads = 0;
  const storage = new Map();
  const elements = {};
  const element = () => ({style:{},classList:{toggle(){}},appendChild(){},setAttribute(){}});
  load('room', {
    document:{body:element(),getElementById:id=>elements[id] ??= element(),createElement:element},
    getComputedStyle:()=>({fontSize:'20px'}),
    location:{search:'',reload(){reloads++;}},
    sessionStorage:{getItem:key=>storage.get(key),setItem:(key,value)=>storage.set(key,value)},
    EventSource: class {constructor(){return window.auctionRoomStream;}},
    setInterval(){}, performance, console
  });
  for (const build_id of ['old','old','new','new']) send('message',{build_id,phase:'bidding'});
  assert.equal(reloads,1);
  for (const [asked, high_bid, key, big] of [
    [25,0,'Starts at','$25'], [20,0,'Starts at','$20'], [40,0,'Starts at','$40'],
    [45,40,'Next bid $45','$40'], [50,40,'Next bid $50','$40'], [45,40,'Next bid $45','$40'],
    [65,60,'Next bid $65','$60'], [45,40,'Next bid $45','$40']
  ]) {
    send('message',{build_id:'new',phase:'bidding',asked,high_bid});
    assert.equal(elements['bid-key'].textContent,key);
    assert.equal(elements['high-bid'].textContent,big);
  }
  send('message',{build_id:'third',phase:'bidding'});
  assert.equal(reloads,2);
});
