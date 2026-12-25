/* Max and Loulou stroll along the floor.
 *
 * At their spots they are the character-sheet pictures. Walking, each is a
 * small rig: the head cut from that picture, on a drawn body with four legs, a
 * tail and an ear that move. They pass in front of Pedro and the podium and
 * behind the cards, so no text is ever covered.
 *
 * window.dogs.update(state, sale)   called by fx.js on every state
 * window.dogs.walk('stroll'|'cross'|'chase')   start one now (for checking) */
(function () {
  'use strict';
  var BRAND = ((document.currentScript || {}).src || '/static/fx/dogs.js').replace(/fx\/dogs\.js.*$/, 'brand/');
  var WALK = 130, TROT = 320;          // u (1920ths of the stage) a second
  var SHORT = 380;                     // how far they go while bids are open
  var state = null, sale = null, dogs = [], next = Date.now() + 8000, afterSale = null;

  // Each leg swings about its hip; a and b are the two diagonal pairs.
  function leg(pair, x, y, len, w, fill) {
    var f = y + len;
    return '<g class="leg ' + pair + '" style="transform-origin:' + x + 'px ' + y + 'px">' +
      '<path d="M' + (x - w) + ' ' + y + ' Q' + (x - w * 0.7) + ' ' + (y + len * 0.6) + ' ' + (x - w * 0.7) + ' ' + (f - w) +
      ' C' + (x - w * 2.2) + ' ' + (f - w) + ' ' + (x - w * 2.2) + ' ' + f + ' ' + (x - w) + ' ' + f +
      ' L' + (x + w * 0.7) + ' ' + f + ' Q' + (x + w) + ' ' + (y + len * 0.5) + ' ' + (x + w) + ' ' + y + ' Z" fill="' + fill + '"/></g>';
  }

  function rig(d) {
    var id = 'head-' + d.name;
    return '<svg class="dog-walk" viewBox="' + d.view + '" aria-hidden="true">' +
      '<clipPath id="' + id + '"><path d="' + d.headCut + '"/></clipPath>' +
      '<g stroke="#000" stroke-width="' + d.line + '" stroke-linejoin="round" stroke-linecap="round">' +
      '<g class="tail" style="transform-origin:' + d.tailAt + '"><path d="' + d.tail + '" fill="' + d.coat + '"/></g>' +
      d.far + '<g class="trunk"><path d="' + d.body + '" fill="' + d.coat + '"/>' + d.marks + '</g>' + d.near +
      '</g><g class="head"><image href="' + BRAND + d.file + '" width="' + d.pw + '" height="' + d.ph + '" clip-path="url(#' + id + ')"/>' +
      '<g class="ear" style="transform-origin:' + d.earAt + '"><path d="' + d.ear + '" fill="' + d.earFill + '" stroke="#000" stroke-width="' + d.line + '"/></g></g></svg>';
  }

  var TAN = '#D9BD8D', TAN_FAR = '#BFA273', BLACK = '#393939', BLACK_FAR = '#2A2A2A';
  var SPECS = [{
    name: 'max', file: 'dog-max.png', pw: 552, ph: 560, view: '0 0 640 560', line: 7, coat: BLACK,
    far: leg('b', 215, 370, 180, 30, BLACK_FAR) + leg('a', 455, 370, 180, 30, BLACK_FAR),
    near: leg('a', 165, 385, 169, 34, BLACK) + leg('b', 405, 385, 169, 34, BLACK),
    body: 'M130 260 C200 215 300 255 400 262 C500 262 545 300 535 375 C525 455 450 450 370 440 C300 435 250 470 180 455 C105 435 85 330 130 260 Z',
    marks: '<path d="M520 390 C510 340 470 325 440 350" fill="none"/>',
    tailAt: '515px 320px', tail: 'M495 300 C560 270 585 210 560 140 C640 210 650 300 590 345 C560 370 525 368 505 355 Z',
    headCut: 'M0 0 H292 V235 L262 262 L215 245 C190 290 130 335 44 318 L36 232 L0 180 Z',
    earAt: '232px 75px', earFill: BLACK,
    ear: 'M225 66 C262 75 283 140 278 200 C274 255 215 258 204 205 C198 160 210 110 225 66 Z'
  }, {
    name: 'loulou', file: 'dog-loulou.png', pw: 440, ph: 322, view: '0 0 440 322', line: 5, coat: TAN,
    far: leg('b', 175, 215, 100, 19, TAN_FAR) + leg('a', 325, 215, 100, 19, TAN_FAR),
    near: leg('a', 128, 222, 96, 22, TAN) + leg('b', 285, 222, 96, 22, TAN),
    body: 'M100 150 C160 118 230 140 290 140 C350 138 378 170 368 215 C358 268 300 255 240 258 C190 270 130 268 100 240 C70 212 70 170 100 150 Z',
    marks: '<path d="M165 142 C200 130 250 142 322 141 C310 230 180 228 165 142 Z" fill="#393939" stroke="none"/>',
    tailAt: '355px 165px', tail: 'M340 150 C380 130 410 105 434 68 C438 130 412 178 362 192 Z',
    headCut: 'M0 0 H236 V128 L205 152 L165 148 C158 185 110 232 68 236 L66 165 C30 158 0 140 0 110 Z',
    earAt: '172px 38px', earFill: TAN,
    ear: 'M162 32 C198 28 232 70 230 112 C228 152 188 160 170 138 C156 118 150 62 162 32 Z'
  }];
  // Where each sits (the same places the pictures had) and how far it may go.
  var SPOTS = { max: { left: 25, top: 687, w: 189, h: 191, walkW: 219, far: 1640 },
                loulou: { left: 339, top: 734, w: 205, h: 149, walkW: 205, far: 1340 } };

  function build() {
    var stage = document.querySelector('.stage');
    if (!stage || dogs.length) return;
    dogs = SPECS.map(function (d) {
      var p = SPOTS[d.name], el = document.createElement('div');
      el.className = 'dog';
      el.id = 'dog-' + d.name;
      el.setAttribute('aria-hidden', 'true');
      el.style.cssText = 'left:calc(' + p.left + ' * var(--u));top:calc(' + p.top + ' * var(--u));width:calc(' +
        p.w + ' * var(--u));height:calc(' + p.h + ' * var(--u))';
      el.innerHTML = '<div class="dog-face"><div class="dog-bounce"><img src="' + BRAND + d.file + '" alt="">' + rig(d) + '</div></div>';
      el.querySelector('.dog-walk').style.width = 'calc(' + p.walkW + ' * var(--u))';
      stage.appendChild(el);
      return { el: el, far: p.far, move: null, timer: null };
    });
    stage.classList.add('dogs-live');   // hides the still dogs drawn with Pedro
  }

  function still() { return window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches; }
  function busy() { return dogs.some(function (d) { return d.move || d.timer; }); }
  function unit() { return Math.min(window.innerWidth / 1920, window.innerHeight / 1080); }

  function sit(d) {
    clearTimeout(d.timer);
    d.timer = null;
    if (d.move) { d.move.onfinish = null; d.move.cancel(); d.move = null; }
    d.el.classList.remove('walking', 'trotting', 'back', 'right');
  }

  function leg2(d, from, to, speed, done) {
    d.el.classList.toggle('right', to > from);
    var u = unit();
    d.move = d.el.animate([{ transform: 'translateX(' + from * u + 'px)' }, { transform: 'translateX(' + to * u + 'px)' }],
      { duration: Math.abs(to - from) / speed * 1000, fill: 'forwards', easing: 'linear' });
    d.move.onfinish = done;
  }

  // Out to `far`, turn round, come home, sit.
  function outAndBack(d, far, speed, wait) {
    d.timer = setTimeout(function () {
      d.timer = null;
      d.el.classList.add('walking');
      d.el.classList.toggle('trotting', speed === TROT);
      leg2(d, 0, far, speed, function () { leg2(d, far, 0, speed, function () { sit(d); }); });
    }, wait || 0);
  }

  function walk(kind) {
    if (!dogs.length || busy() || still()) return;
    var max = dogs[0], loulou = dogs[1];
    if (kind === 'chase') {              // the small one after the big one
      outAndBack(max, max.far, TROT, 0);
      outAndBack(loulou, loulou.far, TROT, 450);
    } else if (kind === 'cross') {
      var both = Math.random() < 0.4, one = dogs[Math.random() < 0.5 ? 0 : 1];
      (both ? dogs : [one]).forEach(function (d, i) { outAndBack(d, d.far, WALK * (i ? 1.1 : 1), i * 900); });
    } else {                             // a short, gentle stroll
      outAndBack(dogs[Math.random() < 0.5 ? 0 : 1], SHORT, WALK, 0);
    }
  }

  function live() { return !!state && /^(bidding|going_once|going_twice)$/.test(state.phase); }
  function clock() { var el = document.getElementById('clock'); return el ? Number(el.textContent) : NaN; }
  // The last ten seconds, and going once and twice, belong to the price.
  function hush() { return live() && (state.phase !== 'bidding' || !(clock() > 10)); }

  function tick() {
    if (!state) return;
    var paused = !!state.paused;
    dogs.forEach(function (d) {
      if (d.move) d.move[paused ? 'pause' : 'play']();
    });
    if (paused) return;
    if (hush()) {
      if (busy()) dogs.forEach(function (d) { sit(d); d.el.animate([{ opacity: 0 }, { opacity: 1 }], 400); });
      return;
    }
    if (busy() || Date.now() < next) return;
    var gentle = live();
    // A stroll there and back takes about six seconds; it must end before the last ten.
    if (gentle && !(clock() > 17)) return;
    next = Date.now() + 25000 + Math.random() * 15000;
    walk(gentle ? 'stroll' : Math.random() < 0.2 ? 'chase' : 'cross');
  }

  function update(s, sold) {
    build();
    var wasSold = sale;
    state = s;
    sale = sold || null;
    if (sale && !wasSold && Math.random() < 0.6) {
      clearTimeout(afterSale);
      afterSale = setTimeout(function () { if (!live()) walk('chase'); }, 2600);
    }
    if (state.paused || hush()) tick();
  }

  window.dogs = { update: update, walk: walk };
  setInterval(function () { try { tick(); } catch (e) { console.error(e); } }, 500);
})();
