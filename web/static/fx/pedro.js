/* PedroBot, full body: the auctioneer on the left of the TV page (his picture,
 * hat and gavel are drawn by pedrobot.js; this file picks the frame).
 *
 *   window.pedro.set('idle' | 'listening' | 'thinking' | 'talking' | 'dance')
 *
 * Safe to call before the picture has loaded. 'dance' lasts DANCE_MS and then
 * goes back to whatever was set before it.
 *
 * brand/pedro-sheet.webp holds 36 frames, 6 across: every 4th frame of the
 * owner's Pedro_Bot.gif, cut to one shared 406x416 box. Frame 0 is standing.
 * Until it loads (or if it fails) the page keeps the head picture. */
(function () {
  'use strict';
  var STATES = ['idle', 'listening', 'thinking', 'talking', 'dance'];
  var FRAMES = 36, COLS = 6, DANCE_MS = 3000;
  // Where this script is, so the page also works when opened from a folder.
  var SHEET = ((document.currentScript || {}).src || '/static/fx/pedro.js')
    .replace(/fx\/pedro\.js.*$/, 'brand/pedro-sheet.webp');

  var early = window.pedro && window.pedro.want;   // set() before this file ran
  var base = 'idle', now = 'idle', timer = null, ticker = null;

  // Per frame, in cell pixels: the head (centre x, top) for the hat, and the
  // hand on the viewer's right for the gavel while dancing.
  var HEADS = [[214,0],[213,31],[214,0],[214,0],[213,31],[214,0],[214,31],[214,31],[214,0],[214,31],[214,0],[213,31],[213,31],[214,0],[216,33],[216,1],[216,1],[200,35],[200,3],[202,34],[202,34],[202,2],[202,35],[202,4],[187,33],[187,33],[187,1],[191,31],[192,0],[192,0],[202,40],[202,8],[213,31],[213,31],[214,0],[213,31]];
  var HANDS = [[338,242],[338,274],[338,242],[338,242],[338,274],[385,201],[385,232],[385,232],[385,201],[338,275],[338,243],[338,274],[338,274],[338,242],[386,232],[385,201],[385,201],[385,232],[385,201],[338,275],[338,275],[338,243],[338,274],[338,242],[386,232],[386,232],[385,201],[385,232],[385,201],[385,201],[338,275],[338,243],[338,274],[338,274],[338,242],[338,274]];

  function frame(n) {
    var el = document.querySelector('.pedro-frame');
    if (!el) return;
    el.setAttribute('viewBox', (n % COLS) * 406 + ' ' + Math.floor(n / COLS) * 416 + ' 406 416');
    document.querySelector('.pedro-hat').setAttribute('transform',
      'translate(' + HEADS[n][0] + ' ' + (HEADS[n][1] + 24) + ') scale(.3) translate(-520 -196)');
    document.querySelector('.pedro-handgavel').setAttribute('transform', 'translate(' + HANDS[n][0] + ' ' + HANDS[n][1] + ')');
  }

  function show(state) {
    now = state;
    clearInterval(ticker);
    var box = document.getElementById('pedro');
    if (!box) return;
    box.setAttribute('data-pedro', state);
    box.classList.remove('dancing');
    frame(0);
    var still = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    if (state !== 'dance' || still) return;
    box.classList.add('dancing');   // both of the sprite's arms, gavel in hand
    var n = 0;
    ticker = setInterval(function () {
      if (!document.querySelector('.fx-paused')) frame(n = (n + 1) % FRAMES);
    }, DANCE_MS / FRAMES);
  }

  function set(state) {
    try {
      if (STATES.indexOf(state) < 0) return;
      clearTimeout(timer);
      if (state === 'dance') timer = setTimeout(function () { show(base); }, DANCE_MS);
      else base = state;
      show(state);
    } catch (e) { console.error(e); }   // never stop the caller
  }

  window.pedro = { set: set };

  var picture = new Image();
  picture.onload = function () {
    var box = document.getElementById('pedro');
    if (!box) return;
    box.classList.add('ready');
    show(now);
  };
  picture.src = SHEET;
  if (early) set(early);
})();
