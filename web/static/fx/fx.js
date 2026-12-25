'use strict';
// The TV show. fx only reacts: fx.update(state, sale) on every render, where
// sale is the winner being celebrated or null, and fx.talk(on) around speech.
// It never changes state and never throws.
//
// Optional slots in the page; a missing slot just skips that effect:
//   #fx-auctioneer #fx-prize #fx-jar, and #clock for the ring.
(function (root) {
  var EXCITED_MS = 1500;
  var RING_FULL_MS = 30000;
  var URGENT_MS = 10000;
  var JAR_FULL = 290;          // a full jar is enough for a payout
  var RING_LENGTH = 2 * Math.PI * 115;

  var state = null;
  var wrappedLots = {};        // lot number -> was wrapped, remembered for the reveal
  var sold = null;             // the winner being celebrated, or null
  var scene = '';
  var excitedTimer = 0, revealTimer = 0;
  var excited = false;
  var started = false, ring = null, receivedAt = 0;

  function $(id) { return document.getElementById(id); }
  function safe(fn) {
    return function () {
      try {
        return fn.apply(null, arguments);
      } catch (err) {
        // Drop back to the plain page rather than leave half a show up.
        if (document.body) document.body.classList.remove('fx-on');
        if (root.console) console.warn('fx:', err);
      }
    };
  }

  // Rewrites a slot only when its content changes, so animations do not restart.
  function show(el, key, html) {
    if (!el || el.getAttribute('data-fx-key') === key) return false;
    el.setAttribute('data-fx-key', key);
    el.innerHTML = html;
    return true;
  }

  function start() {
    if (started) return;
    started = true;
    var clock = $('clock');
    if (clock && clock.parentNode) {
      var wrap = document.createElement('div');
      wrap.className = 'fx-clock';
      clock.parentNode.insertBefore(wrap, clock);
      wrap.innerHTML = '<svg class="fx-ring" viewBox="0 0 250 250" aria-hidden="true">' +
        '<circle class="ring-track" cx="125" cy="125" r="115"/>' +
        '<circle class="ring-left" cx="125" cy="125" r="115" stroke-dasharray="' + RING_LENGTH + '"/></svg>';
      wrap.appendChild(clock);
      ring = wrap;
    }
    setInterval(safe(drawRing), 200);
  }

  function live(s) { return s.phase === 'bidding' || s.phase === 'going_once' || s.phase === 'going_twice'; }

  function drawRing() {
    if (!ring || !state) return;
    var on = !sold && live(state) && (state.paused || !!state.deadline_ms);
    // Count from arrival, like the room clock, so a TV with a wrong clock agrees.
    var ms = state.remaining_ms || 0;
    if (!state.paused) ms = Math.max(0, ms - (Date.now() - receivedAt));
    ring.classList.toggle('urgent', on && !state.paused && ms > 0 && ms <= URGENT_MS);
    var left = on ? Math.min(1, ms / RING_FULL_MS) : 0;
    ring.querySelector('.ring-left').style.strokeDashoffset = String(RING_LENGTH * (1 - left));
  }

  function pose() {
    if (sold) return 'gavel';
    if (scene === 'payout' || scene === 'making_change' || scene === 'trade' || scene === 'steal_pick') return 'cheer';
    if (state.paused && live(state)) return 'paused';
    if (scene === 'going_once') return 'once';
    if (scene === 'going_twice') return 'twice';
    return excited ? 'point' : 'idle';
  }

  function drawAuctioneer() {
    var slot = $('fx-auctioneer');
    if (!slot || !root.fxAuctioneer) return;
    show(slot, 'rig', root.fxAuctioneer());
    slot.setAttribute('data-pose', pose());
  }

  function paying(s) { return !!s.payout && s.payout.per_person > 0; }

  // The middle of the stage: the prize, the reveal, the pot or the sharing.
  function drawArt() {
    var art = root.fxArt, box = $('fx-prize'), lot = state.lot;
    if (!box) return;
    if (sold) {
      var name = sold.contents || sold.name;
      // Only a wrapped prize just sold has something to reveal. A numbered one
      // has nothing, and a stolen one is already open.
      var reveal = wrappedLots[sold.lot] === true && !sold.stolen_from && !art.isNumbered(name);
      show(box, (sold.stolen_from ? 'stolen:' : 'sold:') + sold.lot,
        art.isNumbered(name) ? art.numbered(sold.lot) : reveal ? art.gift(name) : art.candy(name));
      box.classList.toggle('fx-reveal', reveal);
      return;
    }
    box.classList.remove('fx-reveal');
    if (scene === 'payout' || scene === 'making_change') {
      show(box, 'jar', art.jar());
      art.setJarLevel(box, scene === 'making_change' && paying(state) ? 0.2 : state.pot / JAR_FULL);
    } else if (state.steal) {
      show(box, 'steal', art.swap());
    } else if (scene === 'trade') {
      show(box, 'trade', art.trade());
    } else if (!lot) {
      show(box, 'welcome', art.candy('assorted mega bag'));   // never an empty card
    } else if (art.isNumbered(lot.name) && !lot.wrapped) {
      show(box, 'number:' + lot.number, art.numbered(lot.number));
    } else if (lot.wrapped) {
      // A wrapped lot gets the box and nothing else: the page knows no more.
      show(box, 'gift:' + lot.number, art.gift());
    } else {
      show(box, 'candy:' + lot.number + ':' + lot.name, art.candy(lot.name));
    }
  }

  function drawJar() {
    ['fx-jar', 'big-jar'].forEach(function (id) {
      var el = $(id);
      if (!el) return;
      show(el, 'jar', root.fxArt.jar());
      root.fxArt.setJarLevel(el, state.pot / JAR_FULL);
    });
  }

  function draw() {
    if (!state) return;
    var frozen = !!state.paused && live(state);
    document.body.classList.toggle('fx-paused', frozen);
    if (frozen) root.fxParticles.clear();
    drawArt();
    drawJar();
    drawAuctioneer();
    drawRing();
    if (root.dogs) root.dogs.update(state, sold);
  }

  function centerOf(el, fallbackY) {
    var r = el && el.getBoundingClientRect();
    if (r && r.width) return { x: r.left + r.width / 2, y: r.top + r.height / 2 };
    return { x: root.innerWidth / 2, y: root.innerHeight * fallbackY };
  }

  // Effects wait a moment so the art is in place to start from.
  function later(ms, fn) { return setTimeout(safe(fn), ms); }

  function celebrate() {
    // Pedro bangs the gavel first, then dances.
    later(1600, function () { if (root.pedro) root.pedro.set('dance'); });
    var wrapped = wrappedLots[sold.lot] === true && !sold.stolen_from;
    clearTimeout(revealTimer);
    revealTimer = later(wrapped ? 900 : 500, function () {
      if (!sold) return;
      var p = centerOf($('fx-prize'), 0.4);
      root.fxParticles.burst('candy', p.x, p.y, wrapped ? 120 : 60);
      root.fxParticles.burst('candy', root.innerWidth * 0.12, root.innerHeight * 0.85, 70);
      root.fxParticles.burst('candy', root.innerWidth * 0.88, root.innerHeight * 0.85, 70);
    });
  }

  function payCoins() {
    if (root.pedro) root.pedro.set('dance');
    later(400, function () {
      if (sold || !paying(state)) return;
      var p = centerOf($('fx-prize'), 0.4);
      for (var i = 0; i < 4; i++) {
        later(i * 350, function () { root.fxParticles.burst('coin', p.x, p.y, 45); });
      }
    });
  }

  function excite() {
    excited = true;
    clearTimeout(excitedTimer);
    excitedTimer = later(EXCITED_MS, function () { excited = false; drawAuctioneer(); });
  }

  function update(next, sale) {
    if (!next || !root.fxArt || !root.fxParticles) return;
    start();
    var prev = state, wasSold = sold, wasScene = scene;
    if (next !== prev) receivedAt = Date.now();
    state = next;
    sold = sale || null;
    scene = sold ? 'sold' : next.phase;
    if (next.lot) wrappedLots[next.lot.number] = !!next.lot.wrapped;
    document.body.classList.add('fx-on');

    // The first state (page load or reload) only sets the scene: no replays.
    if (prev) {
      if (wasSold && !sold && !(next.winners || []).some(function (w) { return w.lot === wasSold.lot; })) {
        root.fxParticles.clear();   // the sale was undone
      }
      var same = next.lot && prev.lot ? next.lot.number === prev.lot.number : !!(next.steal && prev.steal);
      if (same && next.high_bid > prev.high_bid) excite();
    }
    draw();
    if (prev && sold && (!wasSold || wasSold.lot !== sold.lot || !wasSold.stolen_from !== !sold.stolen_from)) celebrate();
    if (prev && scene === 'steal_pick' && wasScene !== scene) later(400, function () {
      var p = centerOf($('fx-prize'), 0.4);
      root.fxParticles.burst('candy', p.x, p.y, 90);
    });
    // Coins fly when the payout is announced and again when the money moves.
    if (prev && scene !== wasScene && (scene === 'payout' || scene === 'making_change')) payCoins();
  }

  function talk(on) {
    if (document.body) document.body.classList.toggle('fx-talking', !!on);
  }

  root.fx = { update: safe(update), talk: safe(talk) };
})(window);
