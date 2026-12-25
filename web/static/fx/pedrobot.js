'use strict';
// The auctioneer: full-body PedroBot at the podium, in SoyPete's straw boater,
// with a gavel. Same slot, same function name and same [data-pose] groups as
// auctioneer.js (SoyPete, kept unused: load that file instead to go back).
//
// Pedro himself is one cell of brand/pedro-sheet.webp (406 x 416). The gavel arm
// is drawn over it as its own layer so it can swing; the sprite's arm on that
// side is clipped off except while he dances. pedro.js picks the frame and moves
// the hat and the dancing gavel with it.
(function (root) {
  var CREAM = '#F7CE9C', ORANGE = '#E65229', DARK = '#3A3A3A', STRAW = '#F7D986', TEAL = '#00C79A', WOOD = '#B9773D';
  var BRAND = ((document.currentScript && document.currentScript.src) || '/static/fx/').replace(/fx\/[^/]*$/, 'brand/');

  function path(d, fill, extra) { return '<path d="' + d + '" fill="' + (fill || 'none') + '"' + (extra || '') + '/>'; }
  function group(cls, body, extra) { return '<g class="' + cls + '"' + (extra || '') + '>' + body + '</g>'; }
  var BARE = ' stroke="none"';

  // SoyPete's straw boater; pedro.js places it on the head (brim centre 520,196).
  function boater() {
    return group('pedro-hat',
      '<g transform="rotate(-6 520 190)"><ellipse cx="520" cy="196" rx="390" ry="62" fill="' + STRAW + '"/>' +
      path('M305 196 L322 2 C330 -40 710 -40 718 2 L735 196 C640 232 400 232 305 196 Z', STRAW) +
      path('M311 128 C400 160 640 160 729 128 L734 190 C640 228 400 228 306 190 Z', TEAL) +
      '<ellipse cx="520" cy="2" rx="196" ry="26" fill="#FBE7AC"/>' +
      path('M180 205 Q240 222 300 228 M760 224 Q830 214 868 200 M372 40 L368 100 M460 50 L458 108 M580 50 L582 108 M668 40 L672 100', 'none', ' stroke="#C79A3C" stroke-width="9"') +
      '</g>', ' stroke-width="11" transform="translate(214 24) scale(.3) translate(-520 -196)"');
  }

  function body() {
    var eye = function (x) { return '<circle class="pedro-eye" cx="' + x + '" cy="103" r="36" fill="url(#pedro-glow)" stroke="none"/>'; };
    return group('pedro-body',
      '<clipPath id="pedro-noarm"><path clip-rule="evenodd" d="M0 0H406V416H0Z M281 172V296H406V172Z"/></clipPath>' +
      '<radialGradient id="pedro-glow"><stop offset="0" stop-color="#BFF6FF"/><stop offset=".65" stop-color="#00CFFF"/>' +
        '<stop offset="1" stop-color="#00CFFF" stop-opacity="0"/></radialGradient>' +
      '<svg class="pedro-frame" x="0" y="0" width="406" height="416" viewBox="0 0 406 416" overflow="hidden">' +
        '<image href="' + BRAND + 'pedro-sheet.webp" width="2436" height="2496"/></svg>' +
      eye(232) + eye(298) +
      '<ellipse class="pedro-mouth" cx="265" cy="141" rx="15" ry="9" fill="#000" stroke="none"/>' +
      boater() +
      // held in the hand while dancing
      group('pedro-handgavel',
        path('M0 6 L18 -52', 'none', ' stroke-width="14"') + path('M0 6 L18 -52', 'none', ' stroke="#E0A866" stroke-width="7"') +
        '<g transform="rotate(18 20 -58)"><rect x="-10" y="-74" width="60" height="32" rx="8" fill="' + WOOD + '"/></g>',
        ' stroke-width="4"'),
      ' transform="translate(-189 52) scale(3.85)"');
  }

  // The gavel arm, turning about the shoulder at 790,895.
  function armRight() {
    var handle = 'M975 800 L1178 505';
    return group('rig-arm-right',
      path('M858 858 L905 868 L895 945 L852 936 Z', ORANGE) +
      path('M872 852 C930 850 975 815 990 760 L1075 790 C1060 900 975 965 880 955 Z', CREAM) +
      path(handle, 'none', ' stroke-width="62"') + path(handle, 'none', ' stroke="#E0A866" stroke-width="36"') +
      '<g transform="rotate(34 1195 482)">' +
        '<rect x="1070" y="418" width="250" height="128" rx="34" fill="' + WOOD + '"/>' +
        '<rect x="1108" y="418" width="30" height="128" fill="#F18D2B"/><rect x="1252" y="418" width="30" height="128" fill="#F18D2B"/></g>' +
      path('M970 790 C940 735 955 672 1000 668 C1025 650 1075 655 1088 690 C1105 725 1095 765 1075 790 Z', DARK) +
      path('M992 702 Q1030 695 1064 712 M988 738 Q1025 732 1062 750', 'none', ' stroke="#777"'));
  }

  // A wide wooden auction podium with a slanted top; the sound block on it is
  // where the gavel lands.
  function podium() {
    var grain = ' stroke="#8A5328" stroke-width="9"';
    return group('rig-podium',
      path('M1030 1290 L1600 1180 L1562 1630 L1068 1630 Z', WOOD) +
      path('M1090 1335 L1535 1252 L1508 1585 L1116 1585 Z', '#C98A4B') +
      path('M1135 1375 L1300 1346 M1140 1545 L1488 1545 M1160 1420 L1160 1500 M1480 1320 L1470 1500', 'none', grain) +
      path('M1315 1375 L1385 1455 L1315 1535 L1245 1455 Z', '#F18D2B') +
      '<rect x="1015" y="1620" width="600" height="48" rx="14" fill="#8A5328"/>' +
      path('M975 1252 L1640 1112 L1650 1186 L985 1326 Z', '#C98A4B') +
      path('M995 1278 L1628 1145', 'none', grain) +
      path('M972 1214 L1006 1207 L1016 1284 L982 1291 Z', '#8A5328') +
      path('M1232 1146 L1402 1146 L1402 1163 L1232 1199 Z', '#8A5328')) +
      group('rig-impact', path('M1222 1130 L1140 1080 M1262 1096 L1220 1012 M1414 1096 L1466 1016 M1438 1128 L1526 1088', 'none', ' stroke="#FFD166" stroke-width="30"'));
  }

  // Max and Loulou, from the character sheet.
  function dog(cls, file, x, y, w, h) {
    return group(cls, '<image href="' + BRAND + file + '" x="' + x + '" y="' + y + '" width="' + w + '" height="' + h + '"/>');
  }

  function auctioneer() {
    return '<svg class="fx-rig rig-pedro" viewBox="-75 -130 1730 2270" aria-hidden="true" focusable="false">' +
      '<g stroke="#000" stroke-width="13" stroke-linejoin="round" stroke-linecap="round">' +
      group('pedro-all', group('rig-all', group('pedro-lean', body()))) +
      podium() +
      group('pedro-all', group('rig-all', group('pedro-arm', armRight()))) +
      '</g>' +
      dog('rig-dog', 'dog-max.png', -60, 1500, 600, 606) +
      dog('rig-dog second', 'dog-loulou.png', 940, 1650, 650, 474) + '</svg>';
  }

  root.fxAuctioneer = auctioneer;
})(window);
