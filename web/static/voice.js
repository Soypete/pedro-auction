(() => {
  'use strict';
  const button = document.getElementById('sound-enable');
  if (new URLSearchParams(location.search).get('demo') === '1') {
    button.hidden = true;
    return;
  }

  const endpoint = '/api/room/events';
  let stream = window.auctionRoomStream;
  if (!stream) {
    const Native = window.EventSource;
    stream = window.auctionRoomStream = new Native(endpoint);
    // The original room loader constructs a private EventSource. Share our
    // connection with that one constructor call until room.js exports its own.
    const shared = new Proxy(Native, {
      construct(target, args) {
        if (args[0] !== endpoint) return Reflect.construct(target, args);
        window.EventSource = Native;
        return stream;
      }
    });
    window.EventSource = shared;
    window.addEventListener('load', () => {
      if (window.EventSource === shared) window.EventSource = Native;
    }, {once: true});
  }

  const priority = {prompt: 0, sold: 6, call: 5, bid: 4, intro: 3, steal: 3, banter: 1};
  const rank = group => priority[group] ?? 2;
  let newest = -1;
  const audio = new Audio();
  let queue = [], current = null, muted = false, last = -1, blocked = false;
  function talk(on) {
    try { window.fx && window.fx.talk(on); } catch (_) {}
  }
  function speaking(on) {
    window.auctionPrompt = on && current.group === 'prompt';
    window.auctionSpeaking = on;
    window.dispatchEvent(new Event('auction-speaking'));
  }
  let watchdog;
  function stop() {
    clearTimeout(watchdog);
    audio.onloadedmetadata = null;
    if (current) speaking(false);
    current = null;
    audio.onended = audio.onerror = null;
    audio.pause();
    audio.removeAttribute('src');
    audio.load();
    talk(false);
  }
  function cancelPrompt() {
    if (current && current.group === 'prompt') clear();
  }
  window.addEventListener('auction-speech-start', cancelPrompt);
  window.addEventListener('pointerdown', cancelPrompt);
  function advance(seq) {
    if (seq <= newest) return;
    newest = seq;
    queue = [];
    // Finish a winning call, but never start a stale second clip.
    if (current && current.group !== 'sold' && current.group !== 'call') stop();
  }
  function clear() {
    queue = [];
    stop();
  }
  function next() {
    if (muted || current || blocked || !queue.length) return;
    const item = current = queue.shift();
    const finish = () => {
      if (item !== current) return;
      stop();
      next();
    };
    audio.onended = audio.onerror = finish;
    // Include a loading deadline for a broken source that never gets metadata.
    watchdog = setTimeout(finish, 22000);
    audio.onloadedmetadata = () => {
      if (item !== current || !Number.isFinite(audio.duration)) return;
      clearTimeout(watchdog);
      watchdog = setTimeout(finish, audio.duration * 1000 + 2000);
    };
    audio.src = item.url;
    speaking(true);
    audio.play().then(() => {
      if (item !== current) return;
      button.hidden = true;
      if (item.group !== 'unlock') talk(true);
      window.dispatchEvent(new CustomEvent('auction-clip', {detail: {key: item.key, group: item.group, duration: audio.duration || 0}}));
    }).catch(err => {
      if (item !== current) return;
      if (err.name === 'NotAllowedError') {
        blocked = true;
        button.hidden = false;
        if (item.seq === newest && !['countdown', 'banter', 'prompt'].includes(item.group)) queue.unshift(item);
      }
      finish();
    });
  }
  button.addEventListener('click', () => {
    blocked = false;
    if (!queue.length && !current && !muted) {
      // Silent PCM lets the gesture unlock this same element
      // before the auction starts, even when the cache is empty.
      queue.push({group: 'unlock', url: 'data:audio/wav;base64,UklGRiYAAABXQVZFZm10IBAAAAABAAEAQB8AAEAfAAABAAgAZGF0YQIAAACAgA=='});
    }
    next();
  });
  stream.addEventListener('error', () => {
    window.auctionRoomState = null;
    clear();
    last = newest = -1;
  });
  stream.addEventListener('message', event => {
    const state = window.auctionRoomState = JSON.parse(event.data);
    cancelPrompt();
    muted = !!state.muted;
    if (Number.isInteger(state.event_seq)) advance(state.event_seq);
    if (muted) clear();
    else if (current && ['countdown', 'banter'].includes(current.group)) stop();
  });
  stream.addEventListener('voice', event => {
    const msg = JSON.parse(event.data);
    // Go reserves sixteen ordered playback slots per auction event.
    const seq = Math.floor(msg.id / 16);
    if (seq < newest || muted) return;
    // Repeated reminders share a slot. Never queue one or let one
    // displace even the quietest other clip.
    if (msg.group === 'prompt') {
      if (seq !== newest || current || queue.length || blocked || !msg.urls.length ||
          window.auctionCapturing || window.auctionChecking || window.auctionMicOn === false) return;
      queue.push({url: msg.urls[0], group: 'prompt', seq});
      next();
      return;
    }
    if (msg.id <= last) return;
    cancelPrompt();
    last = msg.id;
    advance(seq);
    if (msg.replace && !msg.urls.length) return clear();
    const group = msg.group;
    const timed = group === 'countdown' || group === 'banter';
    if (timed && (blocked || queue.length || (current && current.group !== group))) return;
    if (current && rank(group) >= rank(current.group)) {
      queue = [];
      stop();
    } else if (current && current.group === 'intro') {
      return;
    }
    if (blocked && queue.length && rank(group) >= rank(queue[0].group)) queue = [];
    const urls = group === 'intro' ? msg.urls.slice(0, 1) : msg.urls;
    urls.forEach((url, i) => queue.push({url, group, seq, key: (msg.keys || [])[i]}));
    next();
  });
})();
