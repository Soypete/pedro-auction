'use strict';

var DEMO = /[?&]demo=1/.test(location.search);

var PHASE_LABEL = {
  ready: 'Ready',
  bidding: 'Bidding',
  going_once: 'Going once!',
  going_twice: 'Going twice!',
  settling: 'Settling up',
  steal_pick: 'Pick an item!',
  gift: 'No bids - gift time',
  payout: 'Payout',
  making_change: 'Making change',
  trade: 'Trade & Share'
};

var state = null;
var pending = 20;
var contributor = null;
var settleAmount = 0;
var stealChoice = null; // the lot the host picked, waiting for a yes
var overBalance = null;
var toastTimer = null;
var clockBase = null;

function $(id) { return document.getElementById(id); }
function money(n) { return '$' + (n == null ? 0 : n); }
function pid(name) { return name.toLowerCase(); }
function nameOf(id) {
  var players = state ? state.players : [];
  for (var i = 0; i < players.length; i++) if (players[i].id === id) return players[i].name;
  return id;
}
function clearEl(el) { while (el.firstChild) el.removeChild(el.firstChild); }
function bidPhase() {
  return state && (state.phase === 'bidding' || state.phase === 'going_once' || state.phase === 'going_twice');
}
function canBid() { return bidPhase() && !state.paused; }
function flash(msg) {
  var t = $('toast');
  t.textContent = msg;
  t.classList.remove('hidden');
  if (toastTimer) clearTimeout(toastTimer);
  toastTimer = setTimeout(function () { t.classList.add('hidden'); }, 2500);
}

// onTap runs fn on a click, then ignores the button for a moment, so a double tap
// cannot bid, undo or start twice. Buttons that take each other's place on the
// screen (Start and Pause, Payout and Continue) share one rest: pass samePlace.
var TAP_REST = 700;
var samePlace = { until: 0 };
function onTap(button, fn, rest) {
  rest = rest || { until: 0 };
  button.addEventListener('click', function () {
    var now = performance.now();
    if (now < rest.until) return;
    rest.until = now + TAP_REST;
    button.classList.add('resting');
    setTimeout(function () { button.classList.remove('resting'); }, TAP_REST);
    fn();
  });
}

var grid = $('grid');
var playerEls = {};
// The people come with the first state. They never change while a page is open,
// unless a new auction was started with another list.
function seat(players) {
  if (players.length === Object.keys(playerEls).length && players.every(function (p) { return playerEls[p.id]; })) return;
  clearEl(grid);
  playerEls = {};
  players.forEach(function (p) { addPlayer(p.name); });
}
function addPlayer(name) {
  var b = document.createElement('button');
  b.type = 'button';
  b.className = 'player';
  var nm = document.createElement('span');
  nm.className = 'p-name';
  nm.textContent = name;
  var meta = document.createElement('span');
  meta.className = 'p-meta';
  var bal = document.createElement('span');
  bal.className = 'p-bal';
  var pz = document.createElement('span');
  pz.className = 'p-prizes';
  meta.appendChild(bal);
  meta.appendChild(pz);
  b.appendChild(nm);
  b.appendChild(meta);
  onTap(b, function () { onPlayerTap(name); });
  grid.appendChild(b);
  playerEls[name.toLowerCase()] = { root: b, bal: bal, pz: pz };
}

window.auctionSendAction = function (action, extra) {
  var body = { action: action };
  if (extra) { for (var k in extra) body[k] = extra[k]; }
  return fetch('/api/host/action', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
    signal: AbortSignal.timeout ? AbortSignal.timeout(5000) : undefined
  }).then(function (res) {
    return res.json().catch(function () { return { ok: false, code: 'bad_response', message: 'Bad response from server' }; });
  }).then(function (data) {
    if (!data.ok) {
      if (data.code === 'over_balance' && action === 'bid') {
        overBalance = { player: body.player, amount: body.amount, message: data.message || '' };
        render();
      } else {
        flash(data.message || ('Rejected: ' + data.code));
      }
    }
    return data;
  }).catch(function () {
    flash('Could not reach the server');
    return { ok: false, code: 'network' };
  });
};

window.auctionDemoOverBalance = function (player, amount, message) {
  overBalance = { player: player, amount: amount, message: message || '' };
  render();
};
window.auctionDismissOverBalance = function () {
  overBalance = null;
  render();
};

// minBid is the lowest amount the server accepts now.
function minBid() { return state ? state.min_bid : 20; }

// stepAmount is the bid a +5, +10 or +20 button stands for. With no bid yet,
// +5 is the opening bid and the others go up from there.
function stepAmount(step) { return minBid() - 5 + step; }

// itemKey names what is up for bids: a lot, a steal, or '' between them.
function itemKey(s) {
  if (s.lot) return 'lot ' + s.lot.number;
  return s.steal ? 'steal ' + s.steal.number : '';
}

window.auctionApplyState = function (s) {
  var lotChanged = !state || itemKey(state) !== itemKey(s);
  var bidChanged = !state || state.high_bid !== s.high_bid;
  if (state && bidChanged && s.voice_leader && !s.paused) flash('Heard ' + nameOf(s.high_bidder) + ' · ' + money(s.high_bid));
  state = s;
  seat(s.players);
  // An amount the host has picked stays while the clock moves on.
  if (lotChanged || bidChanged || pending < minBid()) {
    pending = s.asked || minBid();
    $('custom-amount').value = '';
  }
  if (s.asked && document.activeElement !== $('custom-amount')) pending = s.asked;
  if (lotChanged || bidChanged || !bidPhase()) forgetHeard();
  clockBase = { at: performance.now(), remaining: s.remaining_ms || 0 };
  if (s.phase === 'settling') { settleAmount = s.shortfall || 0; }
  else { settleAmount = 0; contributor = null; }
  if (s.phase !== 'steal_pick') stealChoice = null;
  render();
};

function onPlayerTap(name) {
  if (!state) return;
  var id = pid(name);
  if (state.phase === 'gift') {
    var np = state.no_prize || [];
    var ok = np.length === 0 || np.some(function (n) { return n.toLowerCase() === id; });
    if (ok) window.auctionSendAction('gift', { player: id });
    else flash('Only players with no prize can get this item');
    return;
  }
  if (state.phase === 'settling') {
    if (id === state.high_bidder) { flash('That is the winner - pick who is chipping in'); return; }
    contributor = contributor === id ? null : id;
    if (contributor) {
      var bal = 0;
      (state.players || []).forEach(function (p) { if (p.id === contributor) bal = p.balance; });
      settleAmount = Math.min(state.shortfall || 0, bal);
    }
    render();
    return;
  }
  if (canBid()) window.auctionSendAction('bid', { player: id, amount: pending });
}

function renderClock() {
  var el = $('clock');
  if (!state) { el.textContent = '--'; return; }
  var ms;
  if (state.paused) {
    ms = state.remaining_ms || 0;
  } else if (state.deadline_ms) {
    ms = clockBase ? Math.max(0, clockBase.remaining - (performance.now() - clockBase.at)) : (state.remaining_ms || 0);
  } else {
    ms = -1;
  }
  el.textContent = ms < 0 ? '--' : String(Math.ceil(ms / 1000));
  el.classList.toggle('urgent', !state.paused && ms > 0 && ms <= 10000);
  el.classList.toggle('stopped', !!state.paused);
}

function render() {
  if (!state) return;
  var s = state;
  $('phase-label').textContent = PHASE_LABEL[s.phase] || s.phase;
  if (s.lot) {
    $('lot-number').textContent = 'Item ' + s.lot.number + ' of ' + s.total_lots;
    $('lot-name').textContent = s.lot.name + (s.lot.wrapped ? '  \u{1F381}' : '');
    $('lot-clue').textContent = s.lot.clue || '';
  } else if (s.steal) {
    $('lot-number').textContent = 'Steal ' + s.steal.number + ' of ' + s.steal.total;
    $('lot-name').textContent = 'Take any item!';
    $('lot-clue').textContent = 'The winner picks an item that already has a home.';
  } else {
    var next = (s.upcoming || [])[0];
    $('lot-number').textContent = s.completed + ' of ' + s.total_lots + ' done';
    $('lot-name').textContent = s.steal_next ? 'Next: a steal!' : next ? 'Next: Item ' + next : 'All items done';
    $('lot-clue').textContent = '';
  }
  $('high-bid').textContent = s.high_bid > 0 ? money(s.high_bid) : '\u2014';
  $('high-bidder').textContent = s.high_bidder ? nameOf(s.high_bidder) : '\u2014';
  $('pot').textContent = money(s.pot);
  $('pending-amount').textContent = money(pending);
  renderClock();

  var sug = $('suggestion');
  if (s.suggestion && canBid()) {
    sug.textContent = '\u{1F3A4} ' + money(s.suggestion.amount) + ' - ' + (s.suggestion.text || 'mic suggestion') + ' (tap to fill)';
    sug.classList.remove('hidden');
  } else {
    sug.classList.add('hidden');
  }

  (s.players || []).forEach(function (p) {
    var el = playerEls[p.id];
    if (!el) return;
    el.bal.textContent = money(p.balance);
    el.pz.textContent = p.prizes + (p.prizes === 1 ? ' prize' : ' prizes');
    var np = s.no_prize || [];
    var giftable = s.phase === 'gift' && (np.length === 0 || np.indexOf(p.name) >= 0);
    var winner = s.phase === 'settling' && p.id === s.high_bidder;
    var cl = el.root.classList;
    cl.toggle('gift-target', giftable);
    cl.toggle('contributor', s.phase === 'settling' && contributor === p.id);
    cl.toggle('winner', winner);
    cl.toggle('leading', bidPhase() && p.id === s.high_bidder);
    cl.toggle('idle', !(canBid() || giftable || (s.phase === 'settling' && !winner)));
  });

  document.body.setAttribute('data-phase', s.phase);
  setBtn('btn-start', s.phase === 'ready');
  $('btn-start').textContent = s.steal_next ? 'Start steal' : 'Start';
  setBtn('btn-pause', bidPhase());
  $('btn-pause').textContent = s.paused ? 'Resume' : 'Pause';
  setBtn('btn-sold', bidPhase() && !!s.high_bidder);
  setBtn('btn-undo', !!s.can_undo);
  setBtn('btn-skip', bidPhase());
  setBtn('btn-payout', s.phase === 'payout');
  setBtn('btn-continue', s.phase === 'making_change');
  $('btn-mute').textContent = s.muted ? 'Unmute' : 'Mute';
  $('btn-jokes').textContent = s.banter_on ? 'Jokes on' : 'Jokes off';
  $('btn-jokes').setAttribute('aria-checked', String(!!s.banter_on));
  $('btn-effects').textContent = s.effects_on === false ? 'Sound effects off' : 'Sound effects on';
  $('btn-effects').setAttribute('aria-checked', String(s.effects_on !== false));
  var quicks = document.querySelectorAll('.quick');
  for (var i = 0; i < quicks.length; i++) {
    var amount = stepAmount(Number(quicks[i].getAttribute('data-step')));
    quicks[i].disabled = !canBid();
    quicks[i].classList.toggle('picked', canBid() && amount === pending);
    quicks[i].querySelector('small').textContent = money(amount);
  }
  $('custom-amount').disabled = !canBid();

  renderPanel();
  renderCaller();
  renderPedro();

  var modal = $('modal');
  if (overBalance) {
    $('modal-text').textContent = overBalance.message ||
      (nameOf(overBalance.player) + ' cannot cover ' + money(overBalance.amount) + '. Pool cash?');
    modal.classList.remove('hidden');
  } else {
    modal.classList.add('hidden');
  }
}

function setBtn(id, enabled) { $(id).disabled = !enabled; }

onTap($('btn-start'), function () { window.auctionSendAction('start'); }, samePlace);
onTap($('btn-pause'), function () { window.auctionSendAction(state.paused ? 'resume' : 'pause'); }, samePlace);
onTap($('btn-sold'), function () { window.auctionSendAction('sold'); });
onTap($('btn-undo'), function () { window.auctionSendAction('undo'); });
onTap($('btn-skip'), function () { window.auctionSendAction('skip'); });
onTap($('btn-payout'), function () { window.auctionSendAction('payout'); });
onTap($('btn-continue'), function () { window.auctionSendAction('continue'); });
onTap($('btn-mute'), function () { window.auctionSendAction(state.muted ? 'unmute' : 'mute'); });

onTap($('btn-effects'), function () { window.auctionSendAction('toggle_effects'); });

onTap($('btn-jokes'), function () {
  var was = !!state.banter_on;
  window.auctionSendAction('toggle_banter').then(function (data) {
    // The server accepts the switch but stays off when no joke writer is set up.
    setTimeout(function () {
      if (data.ok && !was && !state.banter_on) flash('Jokes are not set up on the laptop');
    }, 600);
  });
});

document.querySelectorAll('.quick').forEach(function (b) {
  b.addEventListener('click', function () {
    pending = stepAmount(Number(b.getAttribute('data-step')));
    publishAsk();
    $('custom-amount').value = '';
    render();
  });
});
$('custom-amount').addEventListener('input', function () {
  var v = parseInt(this.value, 10);
  if (v > 0) { pending = v; publishAsk(); render(); }
});
$('custom-amount').addEventListener('keydown', function (e) {
  if (e.key === 'Enter') { this.blur(); showMore(false); }
});

var phone = matchMedia('(max-width: 600px)');
function placeCustomAmount() {
  if (phone.matches) $('more').appendChild($('custom-amount'));
  else $('suggestion').before($('custom-amount'));
}
phone.addEventListener('change', placeCustomAmount);
placeCustomAmount();
document.addEventListener('dblclick', function (e) { e.preventDefault(); });

$('suggestion').addEventListener('click', function () {
  if (state && state.suggestion) { pending = state.suggestion.amount; render(); }
});
$('btn-allow').addEventListener('click', function () {
  var ob = overBalance;
  overBalance = null;
  render();
  if (ob) window.auctionSendAction('bid', { player: ob.player, amount: ob.amount, override: true });
});
$('btn-cancel').addEventListener('click', function () {
  overBalance = null;
  render();
});

setInterval(renderClock, 250);
