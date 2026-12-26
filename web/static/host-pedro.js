'use strict';
/* Ask Pedro: open the TV's mic for one phrase, or type. Shows the words heard,
   the answer, and a Yes/No card for anything that moves money or a prize.
   Hidden when the laptop runs without Pedro. Uses host.js's $, state, onTap and flash. */

var pedroSeen = '';      // the last thing Pedro showed, to open the box for news only
var pedroOpen = false;
var pedroCard = 0;
var pedroCardAt = 0;

function pedroPost(path, body) {
  return fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
    signal: AbortSignal.timeout ? AbortSignal.timeout(5000) : undefined
  }).then(function (res) { return res.json(); }).then(function (data) {
    if (!data.ok) flash(data.message || 'That did not work');
    return data;
  }).catch(function () { flash('Could not reach the server'); return { ok: false }; });
}

function renderPedro() {
  var p = state.pedro;
  ['btn-pedro', 'call-pedro'].forEach(function (id) {
    $(id).hidden = !p;
    $(id).textContent = p && p.listening ? 'Cancel' : 'Ask Pedro';
  });
  // Who runs the auction: one button that stops Pedro or lets him go on.
  ['btn-show', 'call-show'].forEach(function (id) {
    $(id).hidden = !p || !p.show || p.show === 'waiting';
    $(id).textContent = p && p.show === 'off' ? 'Let Pedro run' : 'Stop Pedro';
  });
  $('btn-wake').hidden = !p;
  if (!p) { $('pedro').classList.add('hidden'); return; }
  $('btn-wake').textContent = p.wake_word ? 'Wake word on' : 'Wake word off';
  $('btn-wake').setAttribute('aria-checked', String(p.wake_word));
  var news = p.listening || p.thinking || p.note || p.answer || p.card
    ? JSON.stringify([p.listening, p.thinking, p.note, p.answer, p.card]) : '';
  if (news && news !== pedroSeen) pedroOpen = true;
  pedroSeen = news;
  $('pedro').classList.toggle('hidden', !pedroOpen);
  var ask = p.card ? p.card.text + '?' : '';
  $('pedro-heard').textContent = (p.heard ? '“' + p.heard + '”' : '') + (p.answer && p.private ? ' (only on your phone)' : '');
  $('pedro-says').textContent = ask ? 'Pedro wants to: ' + ask
    : p.listening ? 'Listening…'
    : p.thinking ? 'Thinking…'
    : p.answer || p.note || (p.ready ? 'Ask or type' : p.show === 'alone' ? 'Pedro is away. The auction goes on without him' : 'Pedro is not available');
  $('pedro-card').classList.toggle('hidden', !p.card);
  $('pedro-send').disabled = p.thinking || !p.ready;
  if (p.card && p.card.id !== pedroCard) { pedroCard = p.card.id; pedroCardAt = performance.now(); }
}

function askPedro() {
  pedroOpen = true;
  renderPedro();
  pedroPost('/api/host/ask', { listen: !(state.pedro && state.pedro.listening) });
}
onTap($('btn-pedro'), askPedro);
onTap($('call-pedro'), askPedro);

$('pedro-form').addEventListener('submit', function (e) {
  e.preventDefault();
  var text = $('pedro-text').value.trim();
  if (!text) return;
  pedroPost('/api/host/ask', { text: text }).then(function (data) {
    if (data.ok) { $('pedro-text').value = ''; $('pedro-text').blur(); }
  });
});
$('pedro-close').addEventListener('click', function () {
  pedroOpen = false;
  if (state.pedro && state.pedro.listening) pedroPost('/api/host/ask', { listen: false });
  renderPedro();
});

onTap($('btn-wake'), function () {
  if (state.pedro) pedroPost('/api/host/ask', { wake_word: !state.pedro.wake_word });
});

['btn-show', 'call-show'].forEach(function (id) {
  onTap($(id), function () {
    if (state.pedro) pedroPost('/api/host/ask', { show: state.pedro.show === 'off' });
  });
});

function answerCard(answer) {
  // A card that has just taken the place of another was not meant.
  if (!state.pedro || !state.pedro.card || performance.now() - pedroCardAt < SWAP_REST) return;
  pedroPost('/api/host/action?card=' + state.pedro.card.id + '&answer=' + answer, {});
}
onTap($('pedro-yes'), function () { answerCard('yes'); });
onTap($('pedro-no'), function () { answerCard('no'); });
