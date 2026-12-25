'use strict';
// Original cartoon art for the TV page, all inline SVG. Pure strings: no DOM.
(function (root) {
  function svg(viewBox, cls, body) {
    return '<svg class="' + cls + '" viewBox="' + viewBox + '" aria-hidden="true" focusable="false">' + body + '</svg>';
  }
  function circle(cx, cy, r, fill, extra) {
    return '<circle cx="' + cx + '" cy="' + cy + '" r="' + r + '" fill="' + fill + '"' + (extra || '') + '/>';
  }
  function rect(x, y, w, h, rx, fill, extra) {
    return '<rect x="' + x + '" y="' + y + '" width="' + w + '" height="' + h + '" rx="' + rx + '" fill="' + fill + '"' + (extra || '') + '/>';
  }
  function path(d, fill, stroke, width) {
    return '<path d="' + d + '" fill="' + (fill || 'none') + '"' +
      (stroke ? ' stroke="' + stroke + '" stroke-width="' + width + '" stroke-linecap="round" stroke-linejoin="round"' : '') + '/>';
  }
  function many(points, fn) { return points.map(function (p) { return fn.apply(null, p); }).join(''); }

  function gumdrop(x, y, s, fill) {
    return '<g transform="translate(' + x + ' ' + y + ') scale(' + s + ')">' +
      path('M-30 30 C-32 -14 -18 -34 0 -34 C18 -34 32 -14 30 30 Z', fill) +
      circle(-10, -14, 5, '#fff', ' opacity=".6"') + '</g>';
  }
  function wrappedSweet(x, y, s, fill, angle) {
    return '<g transform="translate(' + x + ' ' + y + ') rotate(' + (angle || 0) + ') scale(' + s + ')">' +
      path('M-22 0 L-44 -18 L-40 0 L-44 18 Z M22 0 L44 -18 L40 0 L44 18 Z', fill) +
      '<ellipse cx="0" cy="0" rx="26" ry="20" fill="' + fill + '"/>' + path('M-12 -15 Q-2 0 -12 15 M8 -18 Q18 0 8 18', null, '#ffffff', 5) + '</g>';
  }
  function bear(x, y, s, fill) {
    return '<g transform="translate(' + x + ' ' + y + ') scale(' + s + ')" fill="' + fill + '">' +
      circle(-20, -46, 12, fill) + circle(20, -46, 12, fill) + circle(0, -28, 27, fill) +
      '<ellipse cx="0" cy="22" rx="30" ry="34"/>' + circle(-32, 6, 12, fill) + circle(32, 6, 12, fill) +
      circle(-18, 52, 14, fill) + circle(18, 52, 14, fill) +
      circle(-9, -32, 4, '#2a1030') + circle(9, -32, 4, '#2a1030') + path('M-8 -18 Q0 -11 8 -18', null, '#2a1030', 3) + '</g>';
  }
  function cane(x, y, s, angle) {
    var d = 'M10 70 L10 -30 C10 -70 -48 -70 -48 -30';
    return '<g transform="translate(' + x + ' ' + y + ') rotate(' + angle + ') scale(' + s + ')">' + path(d, null, '#fff', 24) +
      '<path d="' + d + '" fill="none" stroke="#ff3b5c" stroke-width="24" stroke-dasharray="17 19"/></g>';
  }
  function mint(x, y, r) {
    var wedges = '';
    for (var i = 0; i < 6; i++) {
      wedges += '<path transform="rotate(' + (i * 60) + ')" d="M0 0 Q' + (r * 0.7) + ' ' + (-r * 0.25) + ' ' + r + ' 0 A' + r + ' ' + r + ' 0 0 1 ' +
        (r * 0.866) + ' ' + (r * 0.5) + ' Q' + (r * 0.4) + ' ' + (r * 0.4) + ' 0 0 Z" fill="#ff3b5c"/>';
    }
    return '<g transform="translate(' + x + ' ' + y + ')">' + circle(0, 0, r, '#fff') + wedges + '</g>';
  }
  function colored(points, r) {
    var colors = ['#ff4d6d', '#ffd166', '#3ddc97', '#4cc9f0', '#b388ff', '#ff9f43'];
    return points.map(function (p, i) { return circle(p[0], p[1], r, colors[i % colors.length]) + circle(p[0] - r / 3, p[1] - r / 3, r / 4, '#fff', ' opacity=".7"'); }).join('');
  }
  var HEAP = [[58, 150], [100, 154], [142, 150], [79, 118], [121, 118], [100, 84]];

  var PICTURES = {
    bears: function () { return bear(58, 118, 0.85, '#3ddc97') + bear(142, 118, 0.85, '#ffd166') + bear(100, 122, 1.05, '#ff4d6d'); },
    worms: function () {
      return path('M22 62 q20 -34 40 0 t40 0 t40 0 t36 -6', null, '#ff5fa2', 24) + path('M22 62 q20 -34 40 0', null, '#3ddc97', 24) +
        path('M26 134 q20 -34 40 0 t40 0 t40 0 t32 -6', null, '#4cc9f0', 24) + path('M106 134 q20 -34 40 0 t32 -6', null, '#ffd166', 24) +
        circle(176, 52, 4, '#2a1030') + circle(176, 124, 4, '#2a1030');
    },
    dinosaurs: function () {
      return path('M22 148 Q50 140 62 112 Q76 80 112 86 L120 46 Q124 26 148 28 Q178 30 176 50 Q174 64 150 62 L148 100 Q158 128 140 142 L140 172 L120 172 L118 148 L90 148 L86 172 L66 172 L66 144 Q48 156 22 148 Z', '#3ddc97') +
        path('M70 96 L78 72 L90 88 L102 66 L112 86', '#ffd166') + circle(154, 44, 5, '#2a1030');
    },
    sharks: function () {
      return path('M20 110 Q70 52 140 82 L182 48 L170 100 L184 146 L142 122 Q80 162 20 110 Z', '#4cc9f0') +
        path('M80 76 L104 32 L118 76 Z', '#4cc9f0') + path('M24 114 Q80 152 130 124 Q78 130 24 114 Z', '#e8f9ff') +
        circle(56, 94, 6, '#2a1030') + path('M38 114 L48 124 L56 116 L66 128 L74 118', null, '#fff', 5);
    },
    licorice: function () {
      return path('M40 176 C20 110 120 130 100 70 S160 40 160 24', null, '#4d3470', 28) +
        '<path d="M40 176 C20 110 120 130 100 70 S160 40 160 24" fill="none" stroke="#a98bd6" stroke-width="10" stroke-dasharray="8 14"/>';
    },
    cottonCandy: function () {
      return path('M88 186 L100 110 L112 186 Z', '#f3d9a4') +
        many([[70, 84, 34], [130, 84, 34], [100, 56, 40], [100, 98, 40], [62, 110, 22], [138, 110, 22]], function (x, y, r) { return circle(x, y, r, '#ff9ecb'); }) +
        circle(84, 56, 14, '#ffd0e6') + circle(122, 82, 10, '#ffd0e6');
    },
    lollipop: function () {
      return rect(94, 100, 12, 90, 6, '#fff') + circle(100, 76, 60, '#ff5fa2') +
        path('M100 76 q14 -2 12 12 q-4 18 -24 12 q-24 -10 -14 -36 q14 -30 46 -18 q34 16 22 52', null, '#fff', 11);
    },
    goldCoins: function () {
      return many([[60, 148], [140, 150], [100, 124], [62, 96], [138, 88], [100, 54]], function (x, y) {
        return circle(x, y, 30, '#e8a93a') + circle(x, y, 22, '#ffd166') + path('M' + x + ' ' + (y - 11) + ' v22 M' + (x - 11) + ' ' + y + ' h22', null, '#e8a93a', 6);
      });
    },
    chocolate: function () {
      var squares = '';
      for (var r = 0; r < 4; r++) {
        for (var c = 0; c < 3; c++) squares += rect(55 + c * 31, 24 + r * 31, 27, 27, 5, '#8a4f2d') + rect(60 + c * 31, 29 + r * 31, 17, 17, 3, '#a8663d');
      }
      return rect(48, 18, 104, 164, 10, '#6b3a1f') + squares + path('M44 120 L156 108 L156 186 L44 186 Z', '#b388ff') + path('M44 136 L156 124', null, '#ffd166', 9);
    },
    buttons: function () { return colored(HEAP.concat([[58, 84], [142, 84], [100, 48]]), 24); },
    popcorn: function () {
      var puffs = many([[66, 74], [90, 56], [116, 60], [138, 76], [80, 86], [106, 82], [126, 92], [100, 38]], function (x, y) {
        return circle(x, y, 20, '#ffcf5c') + circle(x - 5, y - 6, 8, '#fff1c2');
      });
      return puffs + path('M52 92 L148 92 L134 184 L66 184 Z', '#fff') + path('M68 92 L86 92 L90 184 L78 184 Z M114 92 L132 92 L122 184 L110 184 Z', '#ff4d6d');
    },
    taffy: function () { return wrappedSweet(70, 60, 1.25, '#4cc9f0', -20) + wrappedSweet(132, 106, 1.25, '#ff5fa2', 18) + wrappedSweet(74, 150, 1.25, '#e8a93a', -8); },
    gum: function () {
      return circle(70, 120, 44, '#4cc9f0') + circle(136, 132, 36, '#ff5fa2') + circle(118, 64, 40, '#ff9ecb', ' opacity=".85"') +
        circle(104, 50, 10, '#fff', ' opacity=".8"') + circle(56, 106, 9, '#fff', ' opacity=".6"');
    },
    canes: function () { return cane(76, 104, 1.1, -16) + cane(134, 112, 1, 14); },
    mints: function () { return mint(64, 126, 46) + mint(140, 130, 40) + mint(108, 62, 44); },
    drops: function () {
      return many([[66, 70, -20], [134, 92, 24], [78, 140, 10]], function (x, y, a) {
        return '<g transform="translate(' + x + ' ' + y + ') rotate(' + a + ')">' + path('M-46 0 Q-26 -36 0 -34 Q26 -36 46 0 Q26 36 0 34 Q-26 36 -46 0 Z', '#ffe23d') +
          circle(-10, -12, 8, '#fff', ' opacity=".75"') + '</g>';
      });
    },
    jellyBeans: function () {
      var colors = ['#ff4d6d', '#ffd166', '#3ddc97', '#4cc9f0', '#b388ff', '#ff9f43', '#fff'];
      return [[54, 62, 30], [112, 46, -25], [150, 92, 60], [80, 108, -40], [124, 140, 15], [58, 154, -12], [104, 92, 80]].map(function (p, i) {
        return '<ellipse transform="translate(' + p[0] + ' ' + p[1] + ') rotate(' + p[2] + ')" rx="28" ry="18" fill="' + colors[i] + '"/>';
      }).join('');
    },
    popping: function () {
      return path('M54 92 L146 92 L136 186 L64 186 Z', '#b388ff') + path('M54 92 l12 -12 l12 12 l12 -12 l12 12 l12 -12 l12 12 l12 -12 l8 12', '#b388ff') +
        colored([[60, 50], [100, 30], [142, 46], [82, 64], [122, 66], [34, 80], [168, 76]], 9) +
        path('M100 112 l9 18 l20 3 l-15 14 l4 20 l-18 -10 l-18 10 l4 -20 l-15 -14 l20 -3 Z', '#ffd166');
    },
    sourBites: function () {
      return many([[68, 68, '#3ddc97'], [134, 80, '#ff9f43'], [76, 140, '#ff4d6d'], [140, 146, '#ffd166']], function (x, y, c) {
        return gumdrop(x, y, 1.15, c) + many([[-14, 8], [4, -6], [16, 16], [-2, 22]], function (dx, dy) { return circle(x + dx, y + dy, 3, '#fff'); });
      });
    },
    butterscotch: function () { return wrappedSweet(100, 62, 1.6, '#e8a93a', -10) + wrappedSweet(84, 138, 1.5, '#ffb830', 14); },
    candyBar: function () {
      return '<g transform="rotate(-18 100 100)">' + rect(26, 68, 148, 64, 10, '#ff9f43') + rect(60, 68, 80, 64, 0, '#ffd166') +
        path('M26 74 l-14 8 l14 8 l-14 8 l14 8 l-14 8 l14 8 M174 74 l14 8 l-14 8 l14 8 l-14 8 l14 8 l-14 8', '#ff9f43') +
        path('M80 90 h40 M80 110 h40', null, '#b86a12', 8) + '</g>';
    },
    honey: function () {
      return rect(52, 66, 96, 114, 26, '#ffb830') + rect(62, 48, 76, 22, 8, '#c98a4b') + rect(68, 104, 64, 44, 10, '#fff1c2') +
        circle(100, 126, 13, '#ffd166') + path('M70 80 Q62 110 70 150', null, '#ffe29a', 9);
    },
    megaBag: function () {
      return wrappedSweet(58, 56, 0.9, '#4cc9f0', -40) + wrappedSweet(146, 58, 0.9, '#3ddc97', 35) + gumdrop(100, 54, 1, '#ffd166') +
        path('M42 76 L158 76 L172 172 Q100 196 28 172 Z', '#ff5fa2') + path('M40 86 Q100 104 160 86', null, '#ffd166', 12) +
        colored([[70, 128], [102, 148], [134, 126], [100, 116]], 11);
    },
    generic: function () { return gumdrop(64, 134, 1.3, '#3ddc97') + gumdrop(140, 138, 1.2, '#b388ff') + wrappedSweet(100, 66, 1.5, '#ff5fa2', -12); }
  };

  // First match wins, so the specific names come before the broad ones.
  var KEYWORDS = [
    [/grand|assorted|mega/, 'megaBag'],
    [/bear/, 'bears'],
    [/worm/, 'worms'],
    [/dino/, 'dinosaurs'],
    [/shark/, 'sharks'],
    [/licorice/, 'licorice'],
    [/cotton|cloud/, 'cottonCandy'],
    [/lollipop|sucker/, 'lollipop'],
    [/coin|treasure/, 'goldCoins'],
    [/corn/, 'popcorn'],
    [/pop ?rocks/, 'popping'],
    [/bubble|gumball/, 'gum'],
    [/jelly ?bean|jelly ?belly/, 'jellyBeans'],
    [/cane/, 'canes'],
    [/mint/, 'mints'],
    [/butterfinger/, 'candyBar'],
    [/butterscotch/, 'butterscotch'],
    [/honey/, 'honey'],
    [/lemon/, 'drops'],
    [/taffy|caramel|chew|airhead/, 'taffy'],
    [/sour|gumm/, 'sourBites'],
    [/m&m|button|sprinkle/, 'buttons'],
    [/choc|fudge|cocoa/, 'chocolate'],
    [/\bbar\b/, 'candyBar'],
    [/berr(y|ies)/, 'sourBites']
  ];
  function candyKind(name) {
    var n = String(name || '').toLowerCase();
    for (var i = 0; i < KEYWORDS.length; i++) if (KEYWORDS[i][0].test(n)) return KEYWORDS[i][1];
    return 'generic';
  }
  // Brand outlines: shapes that set no stroke of their own get a black one.
  function outlined(body) { return '<g stroke="#000" stroke-width="4" stroke-linejoin="round">' + body + '</g>'; }
  function candy(name) { return svg('0 0 200 200', 'fx-candy', outlined(PICTURES[candyKind(name)]())); }

  // A gift box. With `inside` (the revealed prize name) it can burst open.
  function gift(inside) {
    var prize = inside === undefined ? '' :
      '<g class="gift-prize"><g transform="translate(70 10) scale(.8)">' + outlined(PICTURES[candyKind(inside)]()) + '</g></g>';
    return svg('0 0 300 300', 'fx-gift',
      '<g class="gift-all" stroke="#000" stroke-width="5" stroke-linejoin="round">' + prize +
        '<g class="gift-box">' + rect(62, 144, 176, 130, 10, '#26ABE7') + rect(134, 144, 32, 130, 0, '#F18D2B') + '</g>' +
        '<g class="gift-lid">' + rect(48, 110, 204, 42, 8, '#00CFFF') + rect(134, 110, 32, 42, 0, '#F18D2B') +
          path('M150 110 C90 100 80 56 116 58 C140 60 150 92 150 110 C150 92 160 60 184 58 C220 56 210 100 150 110 Z', '#F18D2B', '#B2499A', 5) +
          circle(150, 106, 14, '#B2499A') + '</g>' +
      '</g>');
  }

  // A prize that is only numbered ("Item 7") is drawn as a wrapped present, so
  // the picture gives no hint of what it is. The colour changes by number.
  var BOXES = [['#26ABE7', '#00CFFF'], ['#00C89A', '#5FE3C2'], ['#B2499A', '#D977C4'], ['#6F2D5F', '#944582'], ['#C72E2E', '#E25555']];
  function isNumbered(name) { return /^item\s*#?\d+$/i.test(String(name || '').trim()); }
  function numbered(n) {
    var box = BOXES[n % BOXES.length];
    return gift().replace(/#26ABE7|#00CFFF/g, function (c) { return box[c === '#26ABE7' ? 0 : 1]; });
  }

  // The pot: a glass jar that fills with coins. level is 0..1.
  function jar() {
    var coins = '';
    for (var row = 0; row < 7; row++) {
      for (var col = 0; col < 5; col++) coins += circle(19 + col * 14 + (row % 2) * 6, 108 - row * 12, 8, '#ffd166', ' stroke="#c98a1c" stroke-width="2"');
    }
    return svg('0 0 100 124', 'fx-jar',
      path('M20 22 Q8 30 8 48 L8 102 Q8 118 24 118 L76 118 Q92 118 92 102 L92 48 Q92 30 80 22 Z', '#ffffff') +
      '<svg x="9" y="22" width="82" height="95" viewBox="9 22 82 95" overflow="hidden"><g class="jar-fill">' + coins + '</g></svg>' +
      path('M20 22 Q8 30 8 48 L8 102 Q8 118 24 118 L76 118 Q92 118 92 102 L92 48 Q92 30 80 22 Z', null, '#000', 5) +
      rect(16, 8, 68, 16, 6, '#6F2D5F', ' stroke="#000" stroke-width="5"') + path('M20 52 L20 92', null, '#ffffff88', 6));
  }
  function setJarLevel(el, level) {
    var fill = el.querySelector('.jar-fill');
    if (fill) fill.style.transform = 'translateY(' + Math.round((1 - Math.max(0, Math.min(1, level))) * 90) + 'px)';
  }

  // A steal: two boxes changing places.
  function swap() {
    function box(x, fill) {
      return rect(x, 90, 110, 90, 10, fill) + rect(x + 45, 90, 20, 90, 0, '#F18D2B') + rect(x - 8, 68, 126, 30, 8, fill) +
        path('M' + (x + 55) + ' 68 C' + (x + 15) + ' 60 ' + (x + 20) + ' 30 ' + (x + 55) + ' 68 C' + (x + 90) + ' 30 ' + (x + 95) + ' 60 ' + (x + 55) + ' 68 Z', '#F18D2B');
    }
    function arrow(d, head) { return path(d, null, '#000', 24) + path(d, null, '#FFD166', 14) + path(head, '#FFD166'); }
    return svg('0 0 460 240', 'fx-swap', '<g stroke="#000" stroke-width="5" stroke-linejoin="round" stroke-linecap="round">' +
      '<g class="swap-box">' + box(56, '#26ABE7') + '</g><g class="swap-box second">' + box(294, '#B2499A') + '</g>' +
      arrow('M140 46 Q230 -6 312 40', 'M330 58 L292 52 L318 20 Z') +
      arrow('M320 204 Q230 250 148 210', 'M130 192 L168 198 L142 230 Z') + '</g>');
  }

  // Two hands passing a sweet between them.
  function trade() {
    function hand(x, flip, sleeve) {
      return '<g transform="translate(' + x + ' 150) scale(' + flip + ' 1)"><g class="trade-hand" stroke="#000" stroke-width="5" stroke-linejoin="round" stroke-linecap="round">' +
        path('M-150 -20 L-60 -16 C-30 -40 20 -34 44 -10 C56 4 44 16 24 10 L0 4 C30 18 34 40 8 42 C-20 46 -50 44 -68 30 L-150 34 Z', '#F2C9A5') +
        path('M-190 -34 L-112 -30 L-112 46 L-190 52 Z', sleeve) + '</g></g>';
    }
    function heart(x, y, s, cls) {
      return '<g transform="translate(' + x + ' ' + y + ') scale(' + s + ')"><path class="trade-heart ' + cls + '" d="M0 14 C-34 -8 -14 -34 0 -14 C14 -34 34 -8 0 14 Z" fill="#B2499A" stroke="#000" stroke-width="4"/></g>';
    }
    return svg('0 0 460 240', 'fx-trade',
      hand(190, 1, '#00C89A') + hand(270, -1, '#6F2D5F') +
      '<g class="trade-sweet">' + wrappedSweet(230, 132, 1.1, '#F18D2B', 0) + '</g>' +
      heart(230, 66, 1.3, 'h1') + heart(178, 46, 0.8, 'h2') + heart(284, 40, 0.9, 'h3'));
  }

  root.fxArt = {
    candyKind: candyKind, candy: candy, isNumbered: isNumbered, numbered: numbered, gift: gift, jar: jar, swap: swap, setJarLevel: setJarLevel, trade: trade
  };
})(window);
