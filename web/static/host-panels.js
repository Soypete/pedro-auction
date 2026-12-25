'use strict';

function renderPanel() {
  var s = state;
  var panel = document.getElementById('panel');
  clearEl(panel);
  if (!s) { panel.classList.add('hidden'); return; }

  var show = false;
  if (s.phase === 'ready') {
    addText(panel, 'Tap Start when the room is ready.');
    show = true;
  } else if (s.phase === 'settling') {
    show = true;
    addStrong(panel, nameOf(s.high_bidder) + (s.steal ? ' won the steal for ' : ' won for ') + money(s.high_bid));
    if (s.shortfall > 0) addText(panel, 'Still short ' + money(s.shortfall) + '. Tap who chips in.');
    if (contributor) {
      addText(panel, 'From');
      addStrong(panel, nameOf(contributor));
      var input = document.createElement('input');
      input.className = 'p-input';
      input.type = 'number';
      input.inputMode = 'numeric';
      input.min = '5';
      input.step = '5';
      input.value = String(settleAmount || 0);
      input.addEventListener('input', function () {
        var v = parseInt(input.value, 10);
        settleAmount = v > 0 ? v : 0;
        tbtn.disabled = settleAmount <= 0;
      });
      panel.appendChild(input);
      var tbtn = addButton(panel, 'Transfer', function () {
        if (settleAmount > 0) {
          window.auctionSendAction('transfer', { from: contributor, player: s.high_bidder, amount: settleAmount });
        }
      });
      tbtn.disabled = settleAmount <= 0;
    }
    addButton(panel, 'Settle', function () { window.auctionSendAction('settle'); }).disabled = s.shortfall > 0;
  } else if (s.phase === 'steal_pick') {
    show = true;
    renderStealPick(panel, s);
  } else if (s.phase === 'gift') {
    show = true;
    if ((s.no_prize || []).length === 0) {
      addText(panel, 'No bids again! Everyone has a prize - gift it to anyone. Tap a glowing name.');
    } else {
      addText(panel, 'No bids! Gift this item to someone with no prize - tap a glowing name.');
    }
  } else if (s.phase === 'payout') {
    show = true;
    if (s.payout && s.payout.per_person > 0) {
      addStrong(panel, money(s.payout.per_person) + ' each, ' + money(s.payout.total) + ' in all');
      addText(panel, money(s.payout.carry) + ' stays in the pot.');
    } else {
      addStrong(panel, 'The pot is growing: ' + money(s.pot));
      addText(panel, 'No payout this time.');
    }
    addButton(panel, 'Payout', function () { window.auctionSendAction('payout'); });
  } else if (s.phase === 'making_change') {
    show = true;
    if (s.payout && s.payout.per_person > 0) {
      addStrong(panel, 'Hand out ' + money(s.payout.per_person) + ' each, ' + money(s.payout.total) + ' in all');
    }
    addText(panel, 'Make change, then continue.');
    addButton(panel, 'Continue', function () { window.auctionSendAction('continue'); });
  } else if (s.phase === 'trade') {
    show = true;
    addText(panel, 'Trade & Share - no prize yet: ');
    addNames(panel, s.no_prize || []);
  }

  panel.classList.toggle('hidden', !show);
}

// renderStealPick lists the items the steal's winner may take, then asks for a
// yes, because the choice moves an item and money between two people.
function renderStealPick(panel, s) {
  var items = s.stealable || [];
  var thief = nameOf(s.high_bidder);
  var pick = items.filter(function (it) { return it.lot === stealChoice; })[0];
  if (pick) {
    addStrong(panel, thief + ' takes ' + pick.name + '. ' + nameOf(pick.player) + ' gets ' + money(s.high_bid));
    addButton(panel, 'Yes, take it!', function () { window.auctionSendAction('steal', { lot: pick.lot }); });
    addButton(panel, 'Pick again', function () { stealChoice = null; render(); }).classList.remove('go');
    return;
  }
  var head = document.createElement('div');
  head.className = 'steal-head';
  panel.appendChild(head);
  addStrong(head, items.length ? thief + ', pick any item!' : 'No item to take this time');
  addButton(head, 'No steal', function () { window.auctionSendAction('skip'); }).classList.remove('go');
  if (!items.length) return;
  var list = document.createElement('div');
  list.className = 'steal-list';
  panel.appendChild(list);
  items.forEach(function (it) {
    var b = addButton(list, it.name + ' ', function () { stealChoice = it.lot; render(); });
    var holder = document.createElement('span');
    holder.className = 'holder';
    holder.textContent = '\u00b7 ' + nameOf(it.player);
    b.appendChild(holder);
  });
}

function addText(panel, text) {
  var sp = document.createElement('span');
  sp.textContent = text;
  panel.appendChild(sp);
}
function addStrong(panel, text) {
  var sp = document.createElement('span');
  sp.className = 'p-strong';
  sp.textContent = text;
  panel.appendChild(sp);
}
function addNames(panel, names) {
  var sp = document.createElement('span');
  sp.className = 'p-names';
  sp.textContent = names.join(', ');
  panel.appendChild(sp);
}
function addButton(panel, label, fn) {
  var b = document.createElement('button');
  b.className = 'p-btn go';
  b.type = 'button';
  b.textContent = label;
  onTap(b, fn, samePlace);
  panel.appendChild(b);
  return b;
}
