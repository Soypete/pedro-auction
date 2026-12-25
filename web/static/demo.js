'use strict';
(function () {
  var page = document.body.getAttribute('data-page');
  var badge = document.getElementById('demo-badge');
  if (badge) badge.classList.remove('hidden');

  var LOTS = [
    [1, 'Gummy Bear Mountain', false, 'A mountain of tiny bears. Do not eat the mountain.', 'Gummy Bear Mountain'],
    [2, 'The Mystery Pouch', true, 'Chewy golden and very patient.', 'Caramel chews'],
    [3, 'Licorice Rope', false, 'Twisty black and very opinionated.', 'Licorice Rope'],
    [4, 'The Enigma Box', true, 'Long thin and very confident.', 'Airheads'],
    [5, 'Sour Patch Party', false, 'First they are sour then they are sweet.', 'Sour Patch Kids'],
    [6, 'Mystery Bag No. 2', true, 'A bag of tiny colorful eggs. They may hatch.', 'Jelly Belly jelly beans'],
    [7, 'Choco Chunk Bar', false, 'A bar with a mission: chunks.', 'Choco Chunk Bar'],
    [8, 'The Riddle Satchel', true, 'Wiggly sour and definitely not a snake.', 'Sour gummy worms'],
    [9, 'Cotton Clouds', false, 'It melts. It is dramatic.', 'Cotton candy'],
    [10, 'Mystery Crate No. 3', true, 'Cool as ice and striped like a candy cane cousin.', 'Peppermint sticks'],
    [11, 'Bubble Gum Bubbles', false, 'Pop responsibly.', 'Bubble gum'],
    [12, 'The Puzzle Box', true, 'Yellow round and extremely sour. Good luck.', 'Lemon drops'],
    [13, 'Caramel Corn', false, 'Crunchy and golden.', 'Caramel corn'],
    [14, 'Mystery Tube No. 4', true, 'Fizzy dark and very awake.', 'Fizzy cola candies'],
    [15, 'Gummy Dinosaur Dig', false, 'Fossilized? No - just chewy.', 'Gummy dinosaurs'],
    [16, 'The Treasure Chest', true, 'Gold coins. Real gold? No. Chocolate. Better.', 'Chocolate gold coins'],
    [17, 'M&M Mountain', false, 'Melts in your mouth not in your hand. Probably.', 'M&M Mountain'],
    [18, 'Mystery Jar No. 5', true, 'Purple bouncy and grapey.', 'Grape gummies'],
    [19, 'Pop Rocks Party', false, 'They pop. You pop with joy.', 'Pop Rocks'],
    [20, 'The Secret Stash', true, 'Buttery golden and sweet as a hug.', 'Butterscotch candies'],
    [21, 'Candy Cane Corner', false, 'Red white and jingly.', 'Candy canes'],
    [22, 'Blue Raspberry Splash', false, 'Blue. So blue. Tastes like a berry at the beach.', 'Blue raspberry gummies'],
    [23, 'Fudge Square', false, 'Rich dark and serious.', 'Fudge square'],
    [24, 'The Golden Ticket Box', true, 'A golden ticket leads to a crispy buttery prize.', 'Butterfinger'],
    [25, 'Taffy Pull', false, 'Stretch it. It stretches back.', 'Salt water taffy'],
    [26, 'Gummy Shark Tank', false, 'Sharp? No. Chewy. A little scary in a good way.', 'Gummy sharks'],
    [27, 'Peppermint Pile', false, 'Cool and crunchy.', 'Peppermints'],
    [28, 'The Last Mystery', true, 'Sweet like honey and zingy like lemon.', 'Honey lemon chews'],
    [29, 'The Grand Finale', false, 'Everything. All of it. The grand finale.', 'Assorted candy mega bag']
  ];
  var NAMES = ['Winnie', 'Otto', 'Nora', 'Gus', 'Felix', 'Quentin', 'Daphne', 'Jasper', 'Marcus', 'Oscar', 'Tessa', 'Zelda', 'Bruno', 'Rosalind', 'Clara', 'Juno', 'Victor', 'Ophelia', 'Astrid', 'Matilda', 'Desmond', 'Ingrid', 'Beatrix', 'Silas', 'Stella', 'Leopold', 'Ivy', 'Ben', 'Penelope'];

  var L = {};
  function initLedger() {
    L.players = {};
    NAMES.forEach(function (n) { L.players[n.toLowerCase()] = { id: n.toLowerCase(), name: n, balance: 100, prizes: 0 }; });
    L.pot = 0; L.bank = 700; L.winners = []; L.completed = 0;
    L.lot = null; L.high_bid = 0; L.high_bidder = null;
    L.phase = 'ready'; L.paused = false; L.muted = false;
    L.deadline = 0; L.remaining = 0;
    L.payout = null; L.shortfall = 0; L.no_prize = [];
    L.can_undo = false; L.upcoming = []; L.suggestion = null;
  }
  function lot(n) { var r = LOTS[n - 1]; return { number: r[0], name: r[1], wrapped: r[2], clue: r[3], contents: r[4] }; }
  function setLot(n) { var r = lot(n); L.lot = { number: r.number, name: r.name, wrapped: r.wrapped, clue: r.clue }; }
  function clock(sec) { L.deadline = Date.now() + sec * 1000; L.remaining = sec * 1000; }
  function bid(amount, name) { L.high_bid = amount; L.high_bidder = name.toLowerCase(); }
  function sell(name, price, n) {
    var p = L.players[name.toLowerCase()];
    p.balance -= price; p.prizes += 1;
    L.pot += price; L.completed += 1;
    L.winners.push({ lot: n, name: lot(n).name, player: name.toLowerCase(), price: price, gift: false, contents: lot(n).contents });
    L.high_bid = 0; L.high_bidder = null;
  }
  function giftTo(name, n) {
    L.players[name.toLowerCase()].prizes += 1;
    L.completed += 1;
    L.winners.push({ lot: n, name: lot(n).name, player: name.toLowerCase(), price: 0, gift: true, contents: lot(n).contents });
    L.high_bid = 0; L.high_bidder = null;
  }
  function noPrize() { L.no_prize = NAMES.filter(function (n) { return L.players[n.toLowerCase()].prizes === 0; }); }
  function upcoming(from) { var u = []; for (var i = from; i <= 29; i++) u.push(i); u.push(3); return u; }
  function allUpcoming() { var u = []; for (var i = 1; i <= 29; i++) u.push(i); return u; }
  function payAll(x) { NAMES.forEach(function (n) { L.players[n.toLowerCase()].balance += x; }); L.pot -= x * 29; }

  function hostState() {
    var players = [];
    NAMES.forEach(function (n) { players.push(L.players[n.toLowerCase()]); });
    return {
      phase: L.phase, paused: L.paused, muted: L.muted,
      now_ms: Date.now(), deadline_ms: L.deadline, remaining_ms: L.remaining,
      completed: L.completed, total_lots: 29, lot: L.lot,
      high_bid: L.high_bid, high_bidder: L.high_bidder, min_bid: L.high_bid > 0 ? L.high_bid + 5 : 20, pot: L.pot,
      payout: L.payout, winners: L.winners.slice(),
      players: players, bank: L.bank, shortfall: L.shortfall,
      no_prize: L.no_prize.slice(), can_undo: L.can_undo,
      upcoming: L.upcoming.slice(), suggestion: L.suggestion
    };
  }
  function roomState(h) {
    return {
      phase: h.phase, paused: h.paused, muted: h.muted,
      now_ms: h.now_ms, deadline_ms: h.deadline_ms, remaining_ms: h.remaining_ms,
      completed: h.completed, total_lots: h.total_lots, lot: h.lot,
      high_bid: h.high_bid, high_bidder: h.high_bidder, pot: h.pot,
      payout: h.payout, winners: h.winners
    };
  }

  var obShown = false;
  window.auctionSendAction = function (action, extra) {
    if (action === 'bid' && !obShown) {
      obShown = true;
      if (window.auctionDemoOverBalance) {
        window.auctionDemoOverBalance(extra.player, extra.amount, 'That bid is over their cash. Pool cash?');
      }
      return Promise.resolve({ ok: false, code: 'over_balance' });
    }
    return Promise.resolve({ ok: true });
  };
  function maybeShowOverBalance() {
    if (!obShown && window.auctionDemoOverBalance) {
      obShown = true;
      window.auctionDemoOverBalance('matilda', 80, 'Matilda only has $55 - the bid is $80. Pool cash?');
      setTimeout(function () { if (window.auctionDismissOverBalance) window.auctionDismissOverBalance(); }, 3000);
    }
  }

  var steps = [];
  function step(ms, name, fn) { steps.push({ ms: ms, name: name, fn: fn }); }

  initLedger();
  step(2500, 'ready-lot1', function () { L.phase = 'ready'; setLot(1); L.upcoming = allUpcoming(); });
  step(1500, 'bidding-lot1', function () { L.phase = 'bidding'; L.can_undo = true; clock(30); });
  step(1500, 'bid-gus-20', function () { bid(20, 'Gus'); clock(10); });
  step(1500, 'bid-nora-25', function () { bid(25, 'Nora'); clock(10); });
  step(2000, 'going-once', function () { L.phase = 'going_once'; bid(30, 'Winnie'); clock(2); });
  step(2000, 'going-twice', function () { L.phase = 'going_twice'; clock(2); });
  step(2500, 'sold-lot1-winnie-30', function () { L.phase = 'ready'; sell('Winnie', 30, 1); setLot(2); L.upcoming = upcoming(2); L.upcoming.pop(); });
  step(1500, 'bidding-lot2', function () { L.phase = 'bidding'; clock(30); });
  step(1500, 'bid-ben-20', function () { bid(20, 'Ben'); clock(10); });
  step(1500, 'bid-ivy-25', function () { bid(25, 'Ivy'); clock(10); });
  step(2000, 'going-once', function () { L.phase = 'going_once'; bid(30, 'Leopold'); clock(2); });
  step(2000, 'going-twice', function () { L.phase = 'going_twice'; clock(2); });
  step(2500, 'sold-lot2-leopold-30', function () { L.phase = 'ready'; sell('Leopold', 30, 2); setLot(3); L.upcoming = upcoming(3); L.upcoming.pop(); });
  step(2500, 'lot3-unsold-to-end', function () { L.phase = 'ready'; setLot(4); L.upcoming = upcoming(4); });
  step(1500, 'bidding-lot4', function () { L.phase = 'bidding'; clock(30); });
  step(1500, 'bid-tessa-20', function () { bid(20, 'Tessa'); clock(10); });
  step(1500, 'bid-juno-25', function () { bid(25, 'Juno'); clock(10); });
  step(2000, 'going-once', function () { L.phase = 'going_once'; clock(2); });
  step(2000, 'going-twice', function () { L.phase = 'going_twice'; clock(2); });
  step(2500, 'sold-lot4-juno-25', function () { L.phase = 'ready'; sell('Juno', 25, 4); setLot(5); L.upcoming = upcoming(5); });
  step(1500, 'bidding-lot5', function () { L.phase = 'bidding'; clock(30); });
  step(1500, 'bid-bruno-20', function () { bid(20, 'Bruno'); clock(10); });
  step(1500, 'bid-felix-25', function () { bid(25, 'Felix'); clock(10); });
  step(1500, 'bid-nora-30', function () { bid(30, 'Nora'); clock(10); });
  step(1500, 'bid-quentin-40', function () { bid(40, 'Quentin'); clock(10); });
  step(2000, 'going-once', function () { L.phase = 'going_once'; clock(2); });
  step(2000, 'going-twice', function () { L.phase = 'going_twice'; clock(2); });
  step(3000, 'payout-pot-growing', function () { L.phase = 'payout'; sell('Quentin', 40, 5); L.payout = { per_person: 0, total: 0, carry: L.pot }; });
  step(2500, 'making-change', function () { L.phase = 'making_change'; });
  step(2000, 'ready-lot6', function () { L.phase = 'ready'; L.payout = null; setLot(6); L.upcoming = upcoming(6); });
  step(1200, 'sold-lot6-clara-25', function () { sell('Clara', 25, 6); setLot(7); L.upcoming = upcoming(7); });
  step(1200, 'sold-lot7-silas-45', function () { sell('Silas', 45, 7); setLot(8); L.upcoming = upcoming(8); });
  step(1200, 'sold-lot8-ingrid-35', function () { sell('Ingrid', 35, 8); setLot(9); L.upcoming = upcoming(9); });
  step(1200, 'sold-lot9-matilda-55', function () { sell('Matilda', 55, 9); setLot(10); L.upcoming = upcoming(10); });
  step(1200, 'sold-lot10-ophelia-85', function () { sell('Ophelia', 85, 10); setLot(11); L.upcoming = upcoming(11); });
  step(3000, 'payout-10-each', function () { L.phase = 'payout'; L.payout = { per_person: 10, total: 290, carry: 80 }; });
  step(2500, 'making-change', function () { L.phase = 'making_change'; payAll(10); });
  step(2000, 'ready-lot11', function () { L.phase = 'ready'; L.payout = null; setLot(11); L.upcoming = upcoming(11); });
  step(1500, 'bidding-lot11-mic-suggestion', function () { L.phase = 'bidding'; clock(30); L.suggestion = { amount: 80, text: 'Mic heard: "eighty"', at_ms: Date.now() }; });
  step(1500, 'bid-matilda-30', function () { bid(30, 'Matilda'); clock(10); L.suggestion = null; });
  step(1500, 'bid-jasper-40', function () { bid(40, 'Jasper'); clock(10); });
  step(3000, 'settling-over-balance', function () { L.phase = 'settling'; bid(80, 'Matilda'); L.shortfall = 25; maybeShowOverBalance(); });
  step(2500, 'transfer-ben-25', function () { L.players.ben.balance -= 25; L.players.matilda.balance += 25; L.shortfall = 0; });
  step(2500, 'sold-lot11-matilda-80', function () { L.phase = 'ready'; sell('Matilda', 80, 11); L.shortfall = 0; setLot(12); L.upcoming = upcoming(12); });
  step(3500, 'gift-lot12', function () { L.phase = 'gift'; noPrize(); });
  step(2500, 'gifted-lot12-nora', function () { L.phase = 'ready'; giftTo('Nora', 12); setLot(13); L.upcoming = upcoming(13); L.no_prize = []; });
  step(2500, 'paused-lot13', function () { L.phase = 'bidding'; clock(30); L.paused = true; });
  step(1500, 'resume-lot13', function () { L.paused = false; clock(30); });
  step(4000, 'trade-and-share', function () { L.phase = 'trade'; L.lot = null; L.completed = 29; L.deadline = 0; L.remaining = 0; noPrize(); });

  function applyCurrent() {
    var h = hostState();
    window.auctionApplyState(page === 'host' ? h : roomState(h));
  }
  var i = 0;
  function run() {
    var s = steps[i];
    s.fn();
    applyCurrent();
    i++;
    if (i >= steps.length) { initLedger(); i = 0; }
    setTimeout(run, s.ms);
  }
  console.log('demo scenes: ' + steps.length);
  steps.forEach(function (s, k) { console.log('  ' + (k + 1) + '. ' + s.name); });
  var m = location.search.match(/[?&]step=(\d+)/);
  var stepN = m ? parseInt(m[1], 10) : 0;
  if (stepN >= 1 && stepN <= steps.length) {
    for (var k = 0; k < stepN; k++) steps[k].fn();
    applyCurrent();
    console.log('demo holding scene ' + stepN + ' of ' + steps.length + ': ' + steps[stepN - 1].name);
  } else {
    setTimeout(run, 600);
  }
})();
