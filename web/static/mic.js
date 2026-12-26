'use strict';

// The same file runs on the TV and in its audio worklet. Only completed
// phrases send audio to the page. No microphone input goes to the speakers.
if (typeof AudioWorkletProcessor !== 'undefined') {
  class Detector extends AudioWorkletProcessor {
    constructor() {
      super();
      this.floor = -68;
      this.history = [];
      this.ticks = 0;
      this.reset();
      this.port.onmessage = ({data}) => {
        this.prompt = data.prompt;
        this.interruptFrames = 0;
        this.notify = data.notify;
        this.enabled = data.enabled;
        this.meter = data.meter;
        this.generation = data.generation;
        this.asking = data.asking; // Ask Pedro: a whole sentence, up to 8 s instead of 3 s
        this.reset();
      };
    }
    reset() {
      this.frames = [];
      this.levels = [];
      this.peak = -90;
      this.phrase = null;
      this.frame = new Float32Array(320);
      this.used = this.voiced = this.quiet = this.discard = 0;
    }
    process(inputs) {
      const input = inputs[0][0];
      if (!input) return true;
      for (const sample of input) {
        this.frame[this.used++] = sample;
        if (this.used === 320) this.feed();
      }
      return true;
    }
    // Look for syllable dips (12–20 dB), with no large foreground peak,
    // long pause or steady fan. Check each 280 ms part of the 1.4 s window
    // so that silence around a single name never erases that call.
    isConversation(mean) {
      let dips = 0, gaps = 0;
      for (let i = 0; i < 70; i += 14) {
        let power = 0;
        for (let j = i; j < i + 14; j++) {
          const e = this.history[j];
          if (e >= mean * 4) return false;
          if (e < mean * .01) gaps++;
          else if (e < mean * .063) dips++;
          power += e;
        }
        if (power / 14 < mean * .25) return false;
      }
      return dips >= 3 && gaps <= 8;
    }
    learnRoom(db, power) {
      // Freeze the reference during a shout. Only levels survive a gate.
      if (this.room !== undefined && this.voiced) return;
      if (this.room === undefined && !this.voiced) this.history.length = 0;
      this.history.push(power);
      if (this.history.length > 70) this.history.shift();
      if (this.history.length < 70) return;
      const mean = this.history.reduce((a,b) => a+b, 0) / 70;
      const level = 10 * Math.log10(Math.max(1e-9, mean));
      if (this.room !== undefined) {
        if (this.discard || db < this.room + 8) this.room += .05 * (level - this.room);
      } else if (level > -58 && this.isConversation(mean)) {
        this.room = level;
        // It may still be one sentence in a quiet room, such as a question to
        // Pedro. Keep it with its ticket until a pause, a shout or 3 s.
        this.phrase = this.frames;
        this.frames = this.frames.slice(-6);
        this.voiced = this.quiet = 0;
      }
    }
    burst(db) {
      if (this.discard) {
        this.discard = db > this.room + 5 ? 12 : this.discard - 1;
        return;
      }
      this.frames.push(this.frame);
      if (this.phrase && this.phrase.push(this.frame) >= 150) {
        // The conversation's ticket cannot timestamp a later bid.
        this.phrase = null;
        if (this.notify) this.port.postMessage({cancel:true, generation:this.generation});
      }
      this.frame = new Float32Array(320);
      if (db > this.room + (this.voiced ? 5 : 8)) {
        this.phrase = null; // a new ticket replaces the old one
        if (!this.voiced && this.notify) this.port.postMessage({start:true,generation:this.generation});
        this.voiced++;
        this.quiet = 0;
      } else if (!this.voiced) {
        if (this.frames.length > 6) this.frames.shift();
        this.quiet = db < this.room - 18 || db < -63 ? this.quiet + 1 : 0;
        if (this.quiet >= 23) {
          this.room = undefined;
          this.history = [];
          this.floor = Math.min(-63, db);
          if (this.phrase) {
            this.frames = this.phrase;
            this.voiced = 4;
            this.finish(10);
          } else this.reset();
        }
        return;
      } else this.quiet++;
      // Keep 120 ms before onset and 60 ms after the last syllable.
      // Discard sustained loud speech through the next pause, so a
      // sentence ending with a name cannot be split at a length cap.
      if (this.quiet >= 12) this.finish(3);
      else if (this.frames.length >= 75) {
        if (this.notify) this.port.postMessage({cancel:true, generation:this.generation});
        this.reset();
        this.discard = 12;
      }
    }
    finish(tail) {
      if (this.voiced >= 4) {
        const count = this.frames.length - Math.max(0, this.quiet - tail);
        const samples = new Float32Array(count * 320);
        for (let i = 0; i < count; i++) samples.set(this.frames[i], i * 320);
        this.port.postMessage({samples, generation:this.generation}, [samples.buffer]);
      } else if (this.notify) this.port.postMessage({cancel:true, generation:this.generation});
      this.reset();
    }
    feed() {
      // Measure 20 ms frames even while gated. Only a level crosses the
      // worklet boundary then, never buffered speech or playback.
      let energy = 0;
      for (const v of this.frame) energy += v * v;
      const db = 10 * Math.log10(Math.max(1e-9, energy / 320));
      if (this.meter && ++this.ticks % 4 === 0) {
        this.port.postMessage({level: Math.max(0, Math.min(1, (db + 80) / 60))});
      }
      this.used = 0;
      // Echo cancellation stays on. During a prompt, loud close speech
      // can stop playback but these frames can never enter a transcription.
      if (this.prompt) {
        this.interruptFrames = db > -22 ? this.interruptFrames + 1 : 0;
        if (this.interruptFrames === 2) this.port.postMessage({interrupt:true, generation:this.generation});
        return;
      }
      if (!this.enabled) return;
      // A request to Pedro sounds like conversation, so do not filter it out.
      if (!this.asking) {
        this.learnRoom(db, energy / 320);
        if (this.room !== undefined) return this.burst(db);
      }
      this.levels.push(db);
      if (this.levels.length > 25) this.levels.shift();
      if (this.voiced) {
        // Keep the peak through a pause, but let a quieter next word take over.
        this.peak = Math.max(db, this.peak - 0.04);
        const tail = this.levels.slice(-5);
        if (db < -63) {
          // An actual silent gap restores sensitivity to soft word endings.
          this.floor = Math.min(this.floor, db);
        } else if (this.quiet >= 4 && Math.max(...tail) - Math.min(...tail) < 4) {
          // A compressor can raise a quiet background by ~0.6 dB per frame.
          this.floor = Math.max(this.floor, db - 2);
        } else if (this.levels.length >= 16) {
          // The lower tail follows sustained background (including gain
          // rising in a pause), not a single loud syllable or transient.
          const recent = this.levels.slice(-16).sort((a,b) => a-b);
          const low = recent[2];
          // In a quiet room a sustained low vowel can look like a fan.
          // Wait for 500 ms above the minimum trigger before relearning.
          const sustained = this.floor >= -63 ||
            (this.levels.length === 25 && Math.min(...this.levels) > -63);
          if (sustained && recent[13] - low < 8 && low > this.floor) {
            this.floor += (low - this.floor) * 0.25;
          }
        }
      }
      const attack = Math.max(-63, Math.min(-20, this.floor + 7));
      // When the room is already below the minimum trigger, retain soft
      // syllables through gaps. In a noisy room use the phrase's contrast.
      const release = this.floor < -63 ? attack - 3 :
        Math.max(attack - 3, Math.min(this.floor + 8, this.peak - 14));
      const loud = db > (this.voiced ? release : attack);
      // Discard an unmodulated noise step, but never discard a name just
      // because the background after it became steady.
      if (this.voiced && this.frames.length < 38 && this.levels.length === 25 && this.peak <= db + 4 &&
          Math.max(...this.levels) - Math.min(...this.levels) < 4) {
        if (this.notify && this.voiced) this.port.postMessage({cancel:true,generation:this.generation});
        this.reset();
        this.floor = db;
        return;
      }
      if (!this.voiced && !loud) {
        this.floor += (db - this.floor) * (db < this.floor ? 0.18 : 0.08);
      }
      this.frames.push(this.frame);
      this.frame = new Float32Array(320);
      if (loud) {
        if (!this.voiced) this.peak = db;
        if (this.notify && !this.voiced) this.port.postMessage({start:true,generation:this.generation});
        this.voiced++;
        this.quiet = 0;
      } else if (!this.voiced) {
        if (this.frames.length > 13) this.frames.shift();
        return;
      } else this.quiet++;
      // 13 frames pre-roll (260 ms), 460 ms gap, 200 ms retained tail.
      if (this.frames.length < (this.asking ? 400 : 150) && this.quiet < 23) return;
      this.finish(10);
    }
  }
  registerProcessor('auction-detector', Detector);
} else {
  setupMic().catch(() => {});
}

function wav(samples) {
  const view = new DataView(new ArrayBuffer(44 + samples.length * 2));
  function label(i, s) {
    for (const ch of s) view.setUint8(i++, ch.charCodeAt(0));
  }
  label(0, 'RIFF');
  view.setUint32(4, view.byteLength - 8, true);
  label(8, 'WAVEfmt ');
  view.setUint32(16, 16, true);
  view.setUint16(20, 1, true);
  view.setUint16(22, 1, true);
  view.setUint32(24, 16000, true);
  view.setUint32(28, 32000, true);
  view.setUint16(32, 2, true);
  view.setUint16(34, 16, true);
  label(36, 'data');
  view.setUint32(40, samples.length * 2, true);
  samples.forEach((v, i) => view.setInt16(44 + 2*i, Math.max(-32768, Math.min(32767, v*32768)), true));
  return view.buffer;
}

async function setupMic() {
  if (location.hostname !== '127.0.0.1' || new URLSearchParams(location.search).get('demo') === '1') return;
  const url = '/api/mic';
  const page = crypto.randomUUID();
  const channel = typeof BroadcastChannel === 'function' && new BroadcastChannel('auction-mic');
  async function micFetch(path, options) {
    const ctx = context;
    const response = await fetch(path, {...options, headers:{...options.headers, 'X-Mic-Page':page}});
    if (ctx && ctx === context && (response.status === 409 || response.status === 410)) {
      stop(response.status === 409 ? 'on in another tab' : 'off · tap to enable', false);
    }
    return response;
  }
  let context, stream, node, timer, heartbeat, pending, retry;
  if (!(await micFetch(url, {redirect: 'error'})).ok) return;
  const button = document.createElement('button');
  button.style.cssText = 'position:fixed;z-index:60;max-width:calc(508 * var(--u));padding:.45em .8em;border-radius:2em;font:bold calc(25 * var(--u)) system-ui;cursor:pointer';
  const label = document.createElement('span');
  const meter = document.createElement('span');
  meter.style.cssText = 'display:block;height:.22em;margin-top:.2em;border-radius:1em;background:#0002';
  meter.setAttribute('aria-hidden', 'true');
  button.append(label, meter);
  document.body.appendChild(button);
  let failures = 0;
  let live = false, asking = false, wasAsking = false, generation = 0, speaking = !!window.auctionSpeaking;
  let mode = 'off', idle = 'tap Next to start', feedback = '', feedbackTimer;
  function display(status = mode) {
    mode = status;
    window.auctionMicOn = mode === 'on';
    meter.style.display = mode === 'on' ? 'block' : 'none';
    button.setAttribute('aria-pressed', String(mode === 'on'));
    if (mode !== 'on') label.textContent = 'Mic ' + mode;
    else if (asking && !pending && !speaking) label.textContent = 'Mic on · Ask Pedro';
    else if (!live && !asking) label.textContent = 'Mic on · ' + idle;
    else if (pending) label.textContent = 'Mic on · checking';
    else if (speaking) label.textContent = 'Mic on · auctioneer talking';
    else label.textContent = feedback || (ready ? 'Mic on · Say start' : 'Mic on · listening');
  }
  function showResult(message) {
    clearTimeout(feedbackTimer);
    feedback = message;
    if (message) feedbackTimer = setTimeout(() => { feedback = ''; display(); }, 3000);
  }
  display('off · tap to enable');
  if (channel) channel.onmessage = () => {
    // Verify against the server in case two clicks crossed in flight.
    if (context && heartbeat) status('on').catch(() => {});
  };
  async function status(state) {
    const response = await micFetch(url + '?state=' + state, {method:'POST', keepalive:true, redirect:'error', signal:AbortSignal.timeout(5000)});
    if (!response.ok) throw Error();
  }
  let enabled, ticket, askedAt, seq, ready, readyTimer, prompting, wasPrompt;
  function cancelClip() {
    const old = ticket;
    ticket = null;
    window.auctionCapturing = false;
    if (old) old.then(id => {
      if (id) return status('cancel&clip=' + id);
    }).catch(() => {});
  }
  function startClip() {
    cancelClip();
    window.auctionCapturing = true;
    window.dispatchEvent(new Event('auction-speech-start'));
    ticket = micFetch(url + '?state=start&seq=' + seq, {
      method:'POST', redirect:'error', signal:AbortSignal.timeout(1500)
    }).then(r => r.ok && r.headers.get('X-Mic-Clip')).catch(() => null);
  }
  function gate() {
    display();
    const active = (live || asking) && !speaking && !pending && !retry;
    window.auctionChecking = !!pending;
    const prompt = !!window.auctionPrompt;
    if (!node || (active === enabled && prompt === prompting && asking === wasAsking)) return;
    if (asking !== wasAsking) cancelClip();
    wasAsking = asking;
    prompting = prompt;
    if (!active) cancelClip();
    enabled = active;
    node.port.postMessage({enabled, prompt, notify:true, meter: true, asking, generation: ++generation});
  }
  window.addEventListener('auction-speaking', () => {
    clearTimeout(timer);
    speaking = true;
    gate();
    if (window.auctionSpeaking) {
      wasPrompt = window.auctionPrompt;
    } else {
      if (context && !wasPrompt && (!live || ready)) status('quiet&seq=' + seq).catch(() => {});
      timer = setTimeout(() => { speaking = false; gate(); }, wasPrompt ? 240 : 300);
    }
  });
  function update(s) {
    seq = s.event_seq;
    clearTimeout(readyTimer);
    ready = s.phase === 'ready' && !s.paused && !!s.voice_ready;
    if (ready && s.voice_wait_ms > 0) {
      readyTimer = setTimeout(() => update({...s, voice_wait_ms:0}), s.voice_wait_ms);
    }
    idle = s.paused ? 'paused' : 'tap Next to start';
    live = (ready && !s.voice_wait_ms) || (!s.paused && ['bidding','going_once','going_twice'].includes(s.phase));
    if (!live || ready) showResult('');
    gate();
  }
  // While the phone waits for a request, the next phrase is Pedro's.
  window.auctionRoomStream.addEventListener('pedro', event => { asking = JSON.parse(event.data).listening; gate(); });
  if (window.auctionRoomState) update(window.auctionRoomState);
  window.auctionRoomStream.addEventListener('message', event => update(JSON.parse(event.data)));
  window.auctionRoomStream.addEventListener('error', () => { clearTimeout(readyTimer); live = false; idle = 'reconnecting'; showResult(''); gate(); });

  function stop(state, notify = true) {
    cancelClip();
    window.auctionChecking = false;
    if (window.auctionPrompt) window.dispatchEvent(new Event('auction-speech-start'));
    showResult('');
    clearInterval(heartbeat);
    heartbeat = null;
    clearTimeout(retry);
    retry = null;
    failures = 0;
    pending?.abort();
    pending = null;
    node?.disconnect();
    node = null;
    enabled = undefined;
    stream?.getTracks().forEach(track => track.stop());
    stream = null;
    context?.close();
    context = null;
    display(state);
    if (notify) status(state).catch(() => {});
  }
  function coolDown() {
    if (!context || retry) return;
    const ctx = context;
    display('retrying');
    retry = setTimeout(async () => {
      try {
        await status('on');
        if (ctx !== context) return;
        retry = null;
        failures = 0;
        display('on');
        gate();
      } catch {
        if (ctx !== context) return;
        retry = null;
        coolDown();
      }
    }, 5000);
    gate();
  }
  async function send({data}) {
    if (!node || data.generation !== generation || pending || retry || (!live && !asking) || speaking) return;
    const forPedro = asking, began = askedAt;
    showResult('');
    const registration = ticket;
    ticket = null;
    const request = pending = new AbortController();
    const timeout = setTimeout(() => request.abort(), 6000);
    gate();
    try {
      const id = registration && await registration;
      if (pending !== request || (!forPedro && !id)) return;
      const response = await micFetch(url + (forPedro ? '?pedro=1&ago=' + Math.round(Date.now() - began) : '?clip=' + id), {method:'POST', headers:{'Content-Type':'audio/wav'},
        body:wav(data.samples), redirect:'error', signal:request.signal});
      if (pending !== request) return;
      if (!response.ok) {
        if (response.headers.get('Retry-After')) return coolDown();
        throw Error();
      }
      failures = 0;
      const hint = response.headers.get('X-Mic-Hint');
      if (ready && hint) showResult(hint);
      const result = response.headers.get('X-Mic-Result');
      if (!live || !result) return;
      if (result === 'no-name') showResult('No name in that');
      else {
        const names = result.split(',').map(id => id[0].toUpperCase() + id.slice(1));
        showResult('Heard ' + names.join(', '));
      }
    } catch {
      if (pending !== request) return;
      if (++failures >= 3) coolDown();
      else showResult('Mic on · check failed');
    } finally {
      clearTimeout(timeout);
      if (pending === request) { pending = null; gate(); }
    }
  }
  button.onclick = async () => {
    if (context) return stop('off');
    button.disabled = true;
    let ctx;
    try {
      ctx = context = new AudioContext({sampleRate:16000});
      await ctx.resume();
      await ctx.audioWorklet.addModule('/static/mic.js');
      const media = await navigator.mediaDevices.getUserMedia({audio:{autoGainControl:true, noiseSuppression:true, echoCancellation:true}});
      if (ctx !== context) { media.getTracks().forEach(track => track.stop()); return; }
      stream = media;
      stream.getAudioTracks()[0].onended = () => stop('unavailable');
      node = new AudioWorkletNode(ctx, 'auction-detector');
      node.port.onmessage = event => {
        if (ctx !== context) return;
        if (event.data.interrupt) {
          if (event.data.generation === generation) window.dispatchEvent(new Event('auction-speech-start'));
          return;
        }
        if (event.data.level === undefined) {
          if (event.data.generation !== generation || !enabled) return;
          if (event.data.start) { askedAt = Date.now(); return asking ? undefined : startClip(); }
          if (event.data.cancel) return cancelClip();
          return send(event);
        }
        const fill = Math.round(event.data.level * 100);
        meter.style.background = `linear-gradient(to right, ${enabled ? '#008457' : '#986419'} ${fill}%, #0002 ${fill}%)`;
      };
      ctx.createMediaStreamSource(stream).connect(node).connect(ctx.destination);
      await status('claim');
      if (ctx !== context) return;
      if (channel) channel.postMessage('claimed');
      gate();
      display('on');
      heartbeat = setInterval(() => {
        if (!retry) status('on').catch(() => {
          if (ctx === context) coolDown();
        });
      }, 5000);
    } catch { if (ctx === context || !ctx) stop('unavailable'); }
    finally { button.disabled = false; }
  };
  window.addEventListener('pagehide', () => { if (context) stop('off'); });
}
