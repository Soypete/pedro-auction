'use strict';
// Shows the real room page in a frame and feeds it made-up states.
// preview.html#wrapped-sold,... runs those buttons on load.
(function () {
  var LOTS = ['Gummy Bear Mountain', 'Licorice Rope', 'Cotton Clouds', 'Bubble Gum Bubbles', 'Candy Cane Corner',
    'Gummy Shark Tank', 'Gummy Dinosaur Dig', 'Pop Rocks Party', 'Caramel Corn', 'Fudge Square', 'M&M Mountain',
    'Taffy Pull', 'Peppermint Pile', 'Blue Raspberry Splash', 'The Grand Finale', 'Something Unknown'];
  var n = 0, talking = false;
  var s = fresh();

  function fresh() {
    return { phase: 'ready', paused: false, muted: false, deadline_ms: 0, remaining_ms: 0, completed: 0, total_lots: 29,
      lot: null, high_bid: 0, high_bidder: null, pot: 0, payout: null, winners: [] };
  }
  function send(message) { document.getElementById('room').contentWindow.postMessage(message, '*'); }
  function push() {
    if (s.deadline_ms && !s.paused) s.remaining_ms = Math.max(0, s.deadline_ms - Date.now());
    send({ state: s });
  }
  function newLot(wrapped) {
    n += 1;
    s.phase = 'ready'; s.paused = false; s.high_bid = 0; s.deadline_ms = 0; s.remaining_ms = 0; s.payout = null;
    s.lot = { number: n, name: wrapped ? 'Mystery Box ' + n : LOTS[n % LOTS.length], wrapped: wrapped, clue: '' };
    push();
  }
  function clock(seconds) {
    s.phase = 'bidding'; s.paused = false;
    s.deadline_ms = Date.now() + seconds * 1000; s.remaining_ms = seconds * 1000;
  }
  function sell(wrapped) {
    if (!s.lot || s.lot.wrapped !== wrapped) newLot(wrapped);
    var w = { lot: s.lot.number, name: s.lot.name, player: 'ben', price: 25, gift: false,
      contents: wrapped ? 'Lemon drops' : s.lot.name };
    s.winners.push(w);
    s.pot += 25; s.completed += 1; s.phase = 'ready'; s.lot = null; s.deadline_ms = 0; s.high_bid = 0;
    push();
  }

  var ACTIONS = {
    'item-lot': function () { newLot(false); s.lot.name = 'Item ' + n; push(); },
    'item-sold': function () {
      if (!s.lot || s.lot.name.indexOf('Item ') !== 0) ACTIONS['item-lot']();
      var w = { lot: n, name: s.lot.name, player: 'ben', price: 25, gift: false, contents: '' };
      s.winners.push(w); s.pot += 25; s.completed += 1; s.phase = 'ready'; s.lot = null; s.deadline_ms = 0; s.high_bid = 0;
      push();
    },
    'steal': function () {
      if (!s.winners.length) ACTIONS['item-sold']();
      s.lot = null; s.steal = { number: 1, total: 3 }; s.high_bid = 40; s.high_bidder = 'nora'; clock(30); push();
    },
    'steal-pick': function () { if (!s.steal) ACTIONS.steal(); s.phase = 'steal_pick'; s.deadline_ms = 0; push(); },
    'steal-done': function () {
      if (!s.steal) ACTIONS['steal-pick']();
      s.winners = s.winners.map(function (w, i) {
        if (i !== s.winners.length - 1) return w;
        return Object.assign({}, w, { player: 'nora', stolen_from: w.player, stolen_for: 40 });
      });
      s.steal = null; s.phase = 'ready'; s.high_bid = 0; s.high_bidder = null; push();
    },
    'wrapped-lot': function () { newLot(true); },
    'visible-lot': function () { newLot(false); },
    'bid': function () { if (!s.lot) newLot(false); s.high_bid += 5; s.high_bidder = 'nora'; clock(30); push(); },
    'countdown': function () { if (!s.lot) newLot(false); clock(13); push(); },
    'going-once': function () { if (!s.lot) newLot(false); s.high_bid = s.high_bid || 5; s.high_bidder = s.high_bidder || 'nora'; clock(2); s.phase = 'going_once'; push(); },
    'going-twice': function () { if (!s.lot) newLot(false); s.high_bid = s.high_bid || 5; s.high_bidder = s.high_bidder || 'nora'; clock(2); s.phase = 'going_twice'; push(); },
    'wrapped-sold': function () { sell(true); },
    'visible-sold': function () { sell(false); },
    'pot': function () { s.pot = s.pot >= 290 ? 0 : s.pot + 60; push(); },
    'payout': function () {
      s.phase = 'ready'; push();
      s.phase = 'payout'; s.pot = Math.max(s.pot, 300); s.payout = { per_person: 10, total: 290, carry: s.pot - 290 }; push();
    },
    'making-change': function () { s.phase = 'making_change'; s.payout = { per_person: 10, total: 290, carry: 10 }; s.pot = 10; push(); },
    'trade': function () { s.phase = 'trade'; s.lot = null; s.payout = null; push(); },
    'pause': function () {
      if (s.paused) { s.paused = false; clock(s.remaining_ms / 1000 || 10); }
      else { if (s.phase !== 'bidding') { newLot(true); clock(20); push(); } s.remaining_ms = Math.max(0, s.deadline_ms - Date.now()); s.paused = true; }
      push();
    },
    'talk': function () { talking = !talking; send({ talk: talking }); },
    'reload': function () { location.reload(); }
  };
  Object.keys(ACTIONS).forEach(function (key) {
    var b = document.createElement('button');
    b.textContent = key.replace('-', ' ');
    b.addEventListener('click', ACTIONS[key]);
    document.getElementById('buttons').appendChild(b);
  });
  document.getElementById('room').addEventListener('load', function () {
    push();
    location.hash.slice(1).split(',').forEach(function (key) { if (ACTIONS[key]) ACTIONS[key](); });
  });
})();
