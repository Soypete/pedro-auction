/* The party effects director. It listens to the room's own event stream and to
 * 'auction-clip' (voice.js: a clip really started) and, on cue:
 *   "Fire the sprinkle cannons!"   two cannons roll in and fire
 *   any steal                      cannons too
 *   "Sound the trumpets!"          fanfare
 *   "Roll out the licorice carpet!" a red carpet unrolls
 *   "Do the jellybean jig!"        PedroBot dances
 * and plays the small sounds: gavel, coins, bid pop, last-seconds tick.
 * It only reads the page; if anything here fails the auction carries on. */
(function () {
  'use strict';
  var state = null, pending = null, plays = [], carpet = null;

  function still() { return !!(window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches); }
  function sound(name, delay) { if (window.sfx) window.sfx.play(name, delay); }
  function quiet() { return !!state && (state.muted || state.sfx_off); }

  function cannonSVG() {
    var stripes = '';
    for (var x = 40; x < 250; x += 44) stripes += '<path d="M' + x + ' 20 L' + (x + 22) + ' 20 L' + (x - 8) + ' 130 L' + (x - 30) + ' 130 Z" fill="#fff" stroke="none"/>';
    return '<svg viewBox="0 0 260 220" aria-hidden="true"><g stroke="#000" stroke-width="7" stroke-linejoin="round">' +
      '<g class="barrel"><g transform="rotate(-32 90 140)"><clipPath id="cannon-clip"><path d="M52 92 L232 68 L232 162 L52 138 Q30 115 52 92 Z"/></clipPath>' +
      '<path d="M52 92 L232 68 L232 162 L52 138 Q30 115 52 92 Z" fill="#B2499A"/>' +
      '<g clip-path="url(#cannon-clip)">' + stripes + '</g><path d="M52 92 L232 68 L232 162 L52 138 Q30 115 52 92 Z" fill="none"/>' +
      '<rect x="224" y="56" width="30" height="118" rx="12" fill="#00CFFF"/><circle cx="42" cy="115" r="17" fill="#F18D2B"/></g></g>' +
      '<path d="M50 190 L90 122 L140 190 Z" fill="#6F2D5F"/>' +
      '<circle cx="95" cy="172" r="44" fill="#00C89A"/><circle cx="95" cy="172" r="14" fill="#F18D2B"/>' +
      '<path d="M95 130 V158 M95 186 V214 M53 172 H81 M109 172 H137" /></g></svg>';
  }

  // Roll in, fire `lead` ms later, recoil, roll away. About three seconds.
  var lastShot = 0;
  function cannons(lead) {
    // One salvo at a time: a clip that starts late must not fire them again.
    if (Date.now() - lastShot < 6000) return;
    lastShot = Date.now();
    sound('boom', lead);
    var stage = document.querySelector('.stage');
    if (still() || !stage || !stage.animate) return;
    ['left', 'right'].forEach(function (side) {
      var el = document.createElement('div');
      el.className = 'cannon ' + side;
      el.style.cssText = 'position:absolute;z-index:4;pointer-events:none;top:calc(680 * var(--u));width:calc(260 * var(--u));height:calc(220 * var(--u));' + side + ':0';
      el.innerHTML = '<div style="width:100%;height:100%' + (side === 'right' ? ';transform:scaleX(-1)' : '') + '">' + cannonSVG() + '</div>';
      stage.appendChild(el);
      var away = side === 'left' ? '-115%' : '115%', total = lead + 2400;
      el.animate([
        { transform: 'translateX(' + away + ')', offset: 0 }, { transform: 'translateX(0)', offset: Math.min(0.3, lead / total) },
        { transform: 'translateX(0)', offset: (total - 600) / total }, { transform: 'translateX(' + away + ')', offset: 1 }
      ], { duration: total, fill: 'forwards', easing: 'ease-out' });
      setTimeout(function () {
        var barrel = el.querySelector('.barrel');
        barrel.animate([{ transform: 'translate(0,0)' }, { transform: 'translate(-26px,16px)', offset: 0.15 }, { transform: 'translate(0,0)' }], { duration: 500 });
        var r = el.getBoundingClientRect();
        var x = side === 'left' ? r.left + r.width * 0.82 : r.right - r.width * 0.82;
        if (window.fxParticles) window.fxParticles.burst('sprinkle', x, r.top + r.height * 0.2, 170, side === 'left' ? -1.15 : -1.99);
      }, lead);
      setTimeout(function () { el.remove(); }, total + 50);
    });
  }

  function redCarpet() {
    var stage = document.querySelector('.stage');
    if (still() || !stage || carpet || !stage.animate) return;
    carpet = document.createElement('div');
    carpet.setAttribute('aria-hidden', 'true');
    carpet.style.cssText = 'position:absolute;left:0;top:calc(874 * var(--u));width:100%;height:calc(30 * var(--u));background:#C72E2E;' +
      'border:var(--line);transform-origin:0 50%;pointer-events:none';
    stage.insertBefore(carpet, stage.firstChild);   // behind everyone
    carpet.animate([{ transform: 'scaleX(0)' }, { transform: 'scaleX(1)', offset: 0.3 }, { transform: 'scaleX(1)', offset: 0.85 },
      { transform: 'scaleX(1)', opacity: 0 }], { duration: 4000, easing: 'ease-out' });
    setTimeout(function () { carpet.remove(); carpet = null; }, 4050);
  }

  // The voice alternates each winner's two lines, the cannons first.
  function cannonLine(s, winner) {
    var before = s.winners.filter(function (w) { return w.player === winner.player && !w.gift && !w.stolen_from && w.lot !== winner.lot; });
    return before.length % 2 === 0;
  }

  function settle() {   // no clip told us which line: go by the winner
    if (!pending) return;
    var p = pending;
    pending = null;
    if (p.cannons) cannons(700);
  }

  function onState(s) {
    var prev = state;
    state = s;
    if (window.sfx) window.sfx.quiet(quiet());
    if (!prev) return;                    // first state after loading: no replays
    var had = {};
    (prev.winners || []).forEach(function (w) { had[w.lot] = w; });
    (s.winners || []).forEach(function (w) {
      if (w.stolen_from && had[w.lot] && !had[w.lot].stolen_from) {
        sound('knock', 0);
        cannons(700);
      } else if (!had[w.lot] && !w.gift && (s.winners.length - (prev.winners || []).length) === 1) {
        sound('knock', 700);              // as PedroBot's gavel lands
        clearTimeout(pending && pending.timer);
        pending = { cannons: cannonLine(s, w) };
        pending.timer = setTimeout(settle, s.muted ? 0 : 1500);
      }
    });
    var live = /^(bidding|going_once|going_twice)$/.test(s.phase) && !s.paused;
    if (live && s.high_bid > (prev.high_bid || 0)) sound('pop', 0);
    if (s.phase !== prev.phase && (s.phase === 'payout' || s.phase === 'making_change')) sound('coins', 300);
  }

  function onClip(e) {
    var key = (e.detail && e.detail.key) || '', length = (e.detail && e.detail.duration) || 3;
    var m;
    if (/^sold\//.test(key)) {
      var mine = /^sold\/[^/]+\/1$/.test(key), jig = /^sold\/[^/]+\/2$/.test(key);
      if (pending) { clearTimeout(pending.timer); pending = null; }
      // "cannons" is the last word, about half a second before the end.
      if (mine) cannons(Math.max(500, length * 1000 - 600));
      if (jig && window.pedro) window.pedro.set('dance');
    } else if ((m = /^intro\/(\d+)$/.exec(key)) && state && state.lot && !state.lot.wrapped) {
      var opener = (Number(m[1]) - 1) % 3;
      if (opener === 0) sound('fanfare', 0);
      if (opener === 2) redCarpet();
    }
  }

  var last = 0;
  setInterval(function () {             // tick in the last five seconds
    if (!state || state.paused || !/^(bidding|going_once|going_twice)$/.test(state.phase)) { last = 0; return; }
    var el = document.getElementById('clock'), n = el ? Number(el.textContent) : NaN;
    if (n >= 1 && n <= 5 && n !== last) { last = n; sound('tick', 0); }
  }, 200);

  function listen() {
    var stream = window.auctionRoomStream;
    if (!stream) return setTimeout(listen, 300);
    stream.addEventListener('message', function (e) { try { onState(JSON.parse(e.data)); } catch (err) { console.warn(err); } });
    stream.addEventListener('error', function () { state = null; });
  }
  window.addEventListener('auction-clip', function (e) { try { onClip(e); } catch (err) { console.warn(err); } });
  listen();
})();
