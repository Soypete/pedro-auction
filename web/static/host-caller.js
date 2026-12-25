'use strict';
// Automatic bids and tap-to-confirm suggestions share the same ask.
var HEARD_LIFE = 8000;
var SWAP_REST = 350; // a name that replaces another cannot be tapped right away

var heard = null; // {players: [id], until: ms}
var heardTimer = null;
var acceptKey = '';
var acceptReadyAt = 0;
var acceptRest = { until: 0 };
var namesChoice = null; // the host's own choice, until the mic changes
var lastMic = null;

function micState() { return state && state.mic || 'off'; }

window.auctionHeard = function (h) {
  if (!bidPhase() || !h || !Array.isArray(h.players)) return;
  var players = h.players.filter(function (id, i, all) {
    return playerEls.hasOwnProperty(id) && all.indexOf(id) === i;
  }).slice(0, 3);
  if (!players.length) return;
  heard = { players: players };
  clearTimeout(heardTimer);
  heardTimer = setTimeout(function () { forgetHeard(); renderCaller(); }, HEARD_LIFE);
  renderCaller();
};

function forgetHeard() {
  heard = null;
  clearTimeout(heardTimer);
}

// namesOpen: picking a person needs the names, and so does having no mic.
function namesOpen() {
  if (state.phase === 'gift' || state.phase === 'settling') return true;
  if (state.phase === 'steal_pick') return false;
  return namesChoice === null ? micState() !== 'on' : namesChoice;
}

// nextStep is what the Next button does in this phase.
function nextStep() {
  switch (state.phase) {
    case 'ready': return state.steal_next ? { label: 'Start steal', action: 'start' } : { label: 'Start Item ' + ((state.upcoming || [])[0] || ''), action: 'start' };
    case 'payout': return { label: state.payout && state.payout.per_person > 0 ? 'Pay out' : 'Continue', action: 'payout' };
    case 'making_change': return { label: 'Continue', action: 'continue' };
    case 'trade': return { label: 'All done', action: '' };
  }
  return { label: 'Next', action: '' };
}

function renderCaller() {
  if (!state) return;
  const auto = state.voice_bids !== false;
  $('btn-voice-bids').textContent = 'Voice bids: ' + (auto ? 'automatic' : 'I tap');
  $('btn-voice-bids').setAttribute('aria-checked', String(auto));
  if (micState() !== lastMic) { lastMic = micState(); namesChoice = null; }
  var open = namesOpen();
  document.body.classList.toggle('names', open);
  document.body.classList.toggle('no-mic', micState() !== 'on');
  $('btn-names').setAttribute('aria-expanded', String(open));
  $('btn-names').disabled = ['gift', 'settling', 'steal_pick'].indexOf(state.phase) >= 0;

  $('ask-amount').textContent = money(pending);
  $('ask-up').disabled = $('ask-custom').disabled = !canBid();
  $('ask-down').disabled = !canBid() || pending - 5 < minBid();
  $('call-sold').disabled = $('btn-sold').disabled;
  $('call-undo').disabled = $('btn-undo').disabled;
  $('call-pause').disabled = $('btn-pause').disabled;
  $('call-pause').textContent = $('btn-pause').textContent;
  var next = nextStep();
  $('call-next').textContent = next.label;
  $('call-next').disabled = !next.action;
  renderAccept();
}

// renderAccept rebuilds the buttons only when they change, so that a state
// arriving in the middle of a tap does not lose the tap.
function renderAccept() {
  var box = $('accept');
  var wait = !bidPhase() ? (PHASE_LABEL[state.phase] || '')
    : state.paused ? 'Paused'
    : micState() === 'on' ? 'Waiting for a name' : 'Tap Names to pick the bidder';
  var players = heard ? heard.players : [];
  var key = JSON.stringify(players.length ? [players, pending, canBid()] : wait);
  if (key === acceptKey) return;
  var had = box.querySelector('.accept-btn');
  var before = had ? had.getAttribute('data-player') : '';
  if (before && players.length && before !== players[0]) acceptReadyAt = performance.now() + SWAP_REST;
  acceptKey = key;
  clearEl(box);
  box.classList.toggle('waiting', !players.length);
  box.classList.toggle('several', players.length > 1);
  if (!players.length) {
    var w = document.createElement('div');
    w.className = 'accept-wait';
    w.textContent = wait;
    box.appendChild(w);
    return;
  }
  var amount = pending;
  players.forEach(function (id) {
    var b = document.createElement('button');
    b.type = 'button';
    b.className = 'accept-btn';
    b.setAttribute('data-player', id);
    b.textContent = nameOf(id) + ' ' + money(amount);
    b.disabled = !canBid();
    onTap(b, function () {
      if (performance.now() < acceptReadyAt) return;
      forgetHeard();
      window.auctionSendAction('bid', { player: id, amount: amount });
      renderCaller();
    }, acceptRest);
    box.appendChild(b);
  });
}

onTap($('btn-voice-bids'), function () { window.auctionSendAction('toggle_voice_bids'); });
function publishAsk() {
  if (canBid() && pending >= minBid() && pending % 5 === 0) window.auctionSendAction('ask', {amount:pending});
}
function ask(amount) {
  pending = Math.max(minBid(), amount);
  publishAsk();
  $('custom-amount').value = '';
  render();
}
$('ask-up').addEventListener('click', function () { ask(pending + 5); });
$('ask-down').addEventListener('click', function () { ask(pending - 5); });
$('ask-custom').addEventListener('click', function () { showMore(true); $('custom-amount').focus(); });

onTap($('call-sold'), function () { window.auctionSendAction('sold'); });
onTap($('call-next'), function () {
  var next = nextStep();
  if (next.action) window.auctionSendAction(next.action);
}, samePlace);
onTap($('call-undo'), function () { window.auctionSendAction('undo'); });
onTap($('call-pause'), function () { window.auctionSendAction(state.paused ? 'resume' : 'pause'); });
$('btn-names').addEventListener('click', function () { namesChoice = !namesOpen(); renderCaller(); });

function showMore(open) {
  $('more').classList.toggle('open', open);
  $('btn-more').setAttribute('aria-expanded', String(open));
  $('btn-more').textContent = open ? 'Close' : 'More';
}
$('btn-more').addEventListener('click', function () { showMore(!$('more').classList.contains('open')); });
$('more').addEventListener('click', function (e) { if (e.target.closest('button')) showMore(false); });
$('custom-amount').addEventListener('change', function () { showMore(false); });
