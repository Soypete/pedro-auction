'use strict';
// The TV page. Everything stays on one stage: a phase changes the headline, the
// middle and the bid panel, and never covers them.

var DEMO = /[?&]demo=1/.test(location.search);
var PREVIEW = /[?&]preview=1/.test(location.search); // driven by fx/preview.html

var SOLD_MS = 3500;
var OPENING_BID = 20;   // fallback for previews
var STEAL_MS = 5000;    // longer: there are two names and a sum to read

var state = null;
var prevWinnerCount = 0;
var hasBaseline = false;
var sale = null;        // the winner entry being celebrated: a sale or a steal
var saleTimer = null;
var clockBase = null;

function $(id) { return document.getElementById(id); }
function money(n) { return '$' + (n == null ? 0 : n); }
function cap(s) { return s ? s.charAt(0).toUpperCase() + s.slice(1) : s; }
function clearEl(el) { while (el.firstChild) el.removeChild(el.firstChild); }
function isLive(s) { return s.phase === 'bidding' || s.phase === 'going_once' || s.phase === 'going_twice'; }

window.auctionApplyState = function (s) {
  var newWinner = null, newSteal = null;
  if (s.winners) {
    // A steal changes an entry in place: it gains stolen_from.
    if (hasBaseline && state) newSteal = s.winners.filter(function (w) {
      return w.stolen_from && !(state.winners || []).some(function (p) { return p.lot === w.lot && p.stolen_from; });
    })[0] || null;
    if (hasBaseline && s.winners.length > prevWinnerCount) {
      newWinner = s.winners[s.winners.length - 1];
    }
    prevWinnerCount = s.winners.length;
    hasBaseline = true;
  }
  state = s;
  clockBase = { at: performance.now(), remaining: s.remaining_ms || 0 };

  // The SOLD scene ends early if the sale is undone or the next bidding opens.
  if (sale && (isLive(s) || !(s.winners || []).some(function (w) {
    return w.lot === sale.lot && !!w.stolen_from === !!sale.stolen_from;
  }))) endSale();
  var party = newSteal || newWinner;
  if (party) {
    endSale();
    sale = party;
    saleTimer = setTimeout(function () { endSale(); render(); }, newSteal ? STEAL_MS : SOLD_MS);
  }
  render();
};

function endSale() {
  clearTimeout(saleTimer);
  sale = null;
}

// A prize that is only a number, like "Item 7": the number is the star.
function isNumbered(name) { return !!window.fxArt && window.fxArt.isNumbered(name); }

// view turns the state into the words on the stage.
function view(s) {
  var lot = s.lot;
  var v = {
    scene: s.paused && isLive(s) ? 'paused' : s.phase,
    headline: '',
    badge: lot && lot.clue ? (lot.wrapped ? 'wrapped' : 'visible') : '',
    title: lot ? lot.name : 'Candy Auctioneer',
    clue: lot ? lot.clue || '' : '',
    bidKey: s.high_bid > 0 ? (isLive(s) && s.asked ? 'Next bid ' + money(s.asked) : 'High bid') : 'Starts at',
    bid: money(s.high_bid > 0 ? s.high_bid : s.asked || OPENING_BID),
    bidder: s.high_bidder ? cap(s.high_bidder) : 'Be the first!'
  };

  if (sale && sale.stolen_from) {
    var item = sale.contents || sale.name;
    if (isNumbered(item)) item = item.replace(/ /g, '\u00a0'); // never "Item" / "1!"
    v.scene = 'sold';
    v.headline = 'SWEET SWAP!';
    v.badge = '';
    v.title = cap(sale.player) + ' takes ' + item + '!';
    v.clue = '';   // the big card already says who gets what
    v.bidKey = cap(sale.stolen_from) + ' gets';
    v.bid = money(sale.stolen_for);
    v.bidder = 'to bid with!';
    return v;
  }
  if (sale) {
    v.scene = 'sold';
    v.headline = sale.gift ? 'A GIFT FOR ' + cap(sale.player).toUpperCase() + '!' : 'SOLD!';
    v.badge = '';
    v.title = sale.contents || sale.name;
    v.clue = (isNumbered(v.title) ? 'Goes to ' : 'Item ' + sale.lot + ' goes to ') + cap(sale.player);
    v.bidKey = sale.gift ? 'A gift for' : 'Sold for';
    v.bid = sale.gift ? 'FREE' : money(sale.price);
    v.bidder = cap(sale.player);
    return v;
  }

  var paying = s.payout && s.payout.per_person > 0;
  switch (v.scene) {
    case 'ready': v.headline = lot ? 'Up next' : 'Get ready!'; break;
    case 'bidding': v.headline = 'Bids are open!'; break;
    case 'going_once': v.headline = 'GOING ONCE!'; break;
    case 'going_twice': v.headline = 'GOING TWICE!'; break;
    case 'paused': v.headline = 'PAUSED'; break;
    case 'settling': v.headline = 'Settling up'; break;
    case 'gift':
      v.headline = 'No bids';
      v.bidKey = 'This one is';
      v.bid = 'FREE';
      v.bidder = 'A gift!';
      break;
    case 'payout':
    case 'making_change':
      v.headline = v.scene === 'making_change' ? 'MAKING CHANGE\u2026' : paying ? 'PAYOUT TIME!' : 'THE POT IS GROWING!';
      v.badge = '';
      v.title = v.scene === 'making_change' ? 'Counting it all out' : paying ? 'Share the pot!' : 'Saving up';
      v.clue = paying ? money(s.payout.total) + ' to hand out' : money(s.pot) + ' and counting\u2026';
      v.bidKey = paying ? 'Everyone gets' : 'The pot';
      v.bid = money(paying ? s.payout.per_person : s.pot);
      v.bidder = paying ? 'each!' : '';
      break;
    case 'trade':
      v.headline = 'TRADE & SHARE';
      v.badge = '';
      v.title = 'Sweets are for sharing';
      v.clue = 'Big winners: want to trade or share a treat? A little sharing goes a long way!';
      break;
  }
  if (s.steal) {
    v.badge = '';
    v.title = 'Steal ' + s.steal.number + ' of ' + s.steal.total;
    v.clue = 'The winner takes any one item!';
    if (v.scene === 'ready' || v.scene === 'bidding') v.headline = 'STEAL TIME!';
    if (v.scene === 'steal_pick') {
      v.headline = 'PICK ANY ITEM!';
      v.clue = s.high_bidder ? cap(s.high_bidder) + ', which one would you like?' : 'Which one will it be?';
      v.bidKey = 'Winning bid';
    }
  }
  return v;
}

function renderClock() {
  if (!state) return;
  var el = $('clock');
  var on = !sale && isLive(state) && (state.paused || !!state.deadline_ms);
  var ms = state.paused ? state.remaining_ms || 0 :
    Math.max(0, clockBase.remaining - (performance.now() - clockBase.at));
  el.textContent = on ? String(Math.ceil(ms / 1000)) : '--';
  el.classList.toggle('urgent', on && !state.paused && ms > 0 && ms <= 10000);
  el.classList.toggle('stopped', !!state.paused);
  $('clock-box').classList.toggle('invisible', !on);
}

function span(cls, text) {
  var el = document.createElement('span');
  el.className = cls;
  el.textContent = text;
  return el;
}

function renderWinners() {
  var list = $('winners-list');
  clearEl(list);
  var recent = ((state && state.winners) || []).slice(-4).reverse();
  if (!recent.length) {
    list.appendChild(span('winner-empty fx-text', 'No winners yet - the fun is about to start!'));
    return;
  }
  recent.forEach(function (x) {
    var d = document.createElement('div');
    d.className = 'winner fx-text';
    var who = document.createElement('div');
    who.className = 'w-who';
    who.appendChild(span('w-name', cap(x.player)));
    who.appendChild(x.stolen_from ? span('w-price', money(x.stolen_for)) :
      x.gift ? span('w-gift', 'gift') : span('w-price', money(x.price)));
    d.appendChild(who);
    d.appendChild(span('w-what', x.contents || x.name));
    list.appendChild(d);
  });
}

// Writes text, then shrinks it until it fits its box in at most `lines` lines.
function setFit(el, text, lines) {
  el.textContent = text;
  el.style.fontSize = '';
  var size = parseFloat(getComputedStyle(el).fontSize);
  var min = size * 0.4;
  function overflows() {
    return el.scrollWidth > el.clientWidth + 1 || el.scrollHeight > size * 1.15 * lines + 4;
  }
  while (size > min && overflows()) {
    size -= 2;
    el.style.fontSize = size + 'px';
  }
}

function render() {
  if (!state) return;
  var v = view(state);
  document.body.setAttribute('data-scene', v.scene);
  $('lot-count').textContent = state.lot && v.scene !== 'sold' ? 'Item ' + state.lot.number + ' of ' + state.total_lots :
    state.completed + ' of ' + state.total_lots + ' done';
  $('wrapped-badge').classList.toggle('hidden', v.badge !== 'wrapped');
  $('visible-badge').classList.toggle('hidden', v.badge !== 'visible');
  $('bid-key').textContent = v.bidKey;
  $('pot').textContent = 'Pot ' + money(state.pot);
  setFit($('headline'), v.headline, 1);
  $('lot-name').classList.toggle('numbered', isNumbered(v.title));
  setFit($('lot-name'), v.title, 2);
  setFit($('lot-clue'), v.clue, 3);
  setFit($('high-bid'), v.bid, 1);
  setFit($('high-bidder'), v.bidder, 1);
  renderClock();
  renderWinners();
  if (window.fx) window.fx.update(state, sale);
}

// A reconnect carries the new server's asset fingerprint. Reload at most
// once per target build, even if the browser keeps an old script cached.
var roomBuild;
function changedBuild(id) {
  if (!id) return false;
  if (!roomBuild) roomBuild = id;
  if (roomBuild === id) return false;
  roomBuild = id;
  try {
    if (sessionStorage.getItem('room-reload') === id) return false;
    sessionStorage.setItem('room-reload', id);
  } catch (_) {}
  location.reload();
  return true;
}

function connect() {
  var es = new EventSource('/api/room/events');
  es.addEventListener('open', function () { $('conn-banner').classList.add('hidden'); });
  es.addEventListener('error', function () { $('conn-banner').classList.remove('hidden'); });
  es.addEventListener('message', function (e) {
    try { var next = JSON.parse(e.data); if (!changedBuild(next.build_id)) window.auctionApplyState(next); } catch (err) { console.warn('room:', err); }
  });
  // Shared with other scripts on this page (sound), which add their own listeners.
  window.auctionRoomStream = es;
}

setInterval(renderClock, 250);
if (document.fonts) document.fonts.ready.then(render); // text is fitted to the real font
window.addEventListener('resize', render);
if (PREVIEW) {
  window.addEventListener('message', function (e) {
    if (e.source !== window.parent || !e.data) return;
    if (e.data.state) window.auctionApplyState(e.data.state);
    if ('talk' in e.data && window.fx) window.fx.talk(e.data.talk);
  });
} else if (!DEMO) {
  connect();
}
