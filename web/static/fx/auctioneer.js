'use strict';
// The auctioneer: the SoyPete cartoon person as an inline SVG rig, traced from
// the character sheet (coordinates are the sheet's pixels), with a straw boater
// and a gavel. fx.css poses the groups through [data-pose] on the slot.
(function (root) {
  var SKIN = '#F2C9A5', HAIR = '#6D2D5C', TEAL = '#00C79A', JEANS = '#2C3D6B', DARK = '#393939',
    EYE = '#41789F', STRAW = '#F7D986', WOOD = '#B9773D';

  function path(d, fill, extra) { return '<path d="' + d + '" fill="' + (fill || 'none') + '"' + (extra || '') + '/>'; }
  function ellipse(cx, cy, rx, ry, fill, extra) {
    return '<ellipse cx="' + cx + '" cy="' + cy + '" rx="' + rx + '" ry="' + ry + '" fill="' + fill + '"' + (extra || '') + '/>';
  }
  function group(cls, body) { return '<g class="' + cls + '">' + body + '</g>'; }
  var BARE = ' stroke="none"';
  // The pictures sit next to this folder, wherever the page was opened from.
  var BRAND = ((document.currentScript && document.currentScript.src) || '/static/fx/').replace(/fx\/[^/]*$/, 'brand/');

  function legs() {
    return path('M165 1652 C160 1590 200 1558 265 1558 C305 1558 345 1570 412 1608 L388 1652 Z', DARK) +
      path('M170 1632 L397 1632') +
      path('M638 1652 L664 1578 C715 1580 760 1555 830 1558 C875 1562 892 1602 890 1652 Z', DARK) +
      path('M645 1632 L890 1632') +
      path('M488 1215 C580 1245 740 1240 818 1195 C826 1350 792 1500 748 1575 L628 1575 C662 1490 682 1410 686 1335 L586 1322 C532 1450 482 1545 432 1612 L328 1565 C392 1468 458 1340 488 1215 Z', JEANS) +
      path('M555 1308 C615 1345 690 1340 748 1297');
  }

  // Viewer's left: the open hand.
  function armLeft() {
    return group('rig-arm-left',
      path('M305 915 C225 995 185 1065 152 1150 C132 1205 100 1248 70 1282 C62 1300 75 1308 92 1300 C118 1282 142 1258 162 1232 L122 1350 C115 1376 148 1384 160 1362 L192 1240 L207 1352 C212 1374 244 1368 242 1345 L232 1240 C262 1252 305 1256 318 1240 C330 1222 300 1214 238 1195 C255 1128 310 1062 400 1022 Z', SKIN) +
      path('M298 910 C335 878 385 852 440 845 L492 928 L395 1025 C372 1022 322 978 298 910 Z', TEAL));
  }

  function shirt() {
    return path('M300 912 C380 852 470 815 548 800 L655 785 C722 862 820 1040 845 1176 C755 1245 570 1248 466 1213 L455 968 Z', TEAL);
  }

  function face() {
    return path('M300 330 C380 190 640 170 785 245 C828 330 845 440 835 540 C818 640 745 702 650 732 L655 788 C625 815 580 816 548 803 C490 750 420 690 370 625 C295 535 275 420 300 330 Z', SKIN);
  }

  function hair() {
    return path('M270 560 C270 660 278 750 300 772 L318 770 L316 650 C335 745 372 825 424 886 L440 882 L404 772 C468 848 545 892 618 888 L628 870 C545 820 445 715 370 620 Z', HAIR) +
      path('M680 722 C690 752 703 772 722 776 L718 740 C735 776 768 800 794 806 L800 794 L776 735 C820 778 872 788 926 778 L928 764 C882 740 815 690 788 635 C760 680 720 710 680 722 Z', HAIR);
  }

  // Hair over the top of the head, ending in pointed locks above the brows.
  function fringe() {
    return path('M262 420 C230 230 330 120 520 112 C690 112 790 170 800 290 L752 248 L738 300 L690 232 C660 232 640 236 625 240 L590 282 L570 232 C520 240 480 250 450 262 L392 326 L388 278 C350 310 320 350 300 385 Z', HAIR);
  }

  function eye(cx, cy, rx, ry, ix, iy, irx, iry) {
    return ellipse(cx, cy, rx, ry, '#fff') + ellipse(ix, iy, irx, iry, EYE) +
      ellipse(ix - irx * 0.6, iy - 10, 15, 16, '#fff', BARE);
  }

  function eyes() {
    return group('rig-eyes',
      eye(511, 437, 82, 87, 481, 461, 51, 56) + eye(798, 408, 62, 66, 778, 425, 40, 44)) +
      group('rig-lids',
        ellipse(511, 437, 85, 90, SKIN) + path('M430 450 Q511 495 592 450') +
        ellipse(798, 408, 65, 69, SKIN) + path('M737 418 Q798 455 859 418')) +
      path('M405 366 L448 389 M388 408 L432 416 M858 318 L835 350 M881 360 L850 378');
  }

  function teeth(d) { return path(d, '#fff', BARE); }
  // Five mouth shapes. "talk" cycles four of them; the rest are for poses.
  function mouths() {
    return group('rig-mouth',
      group('m-open', path('M512 546 C560 560 620 555 672 537 C682 600 668 664 620 665 C575 662 535 600 512 546 Z', '#000') +
        teeth('M524 553 C570 565 615 560 650 551 L646 592 C615 601 575 601 545 592 Z')) +
      group('m-smile', path('M518 556 C560 606 632 598 672 540', 'none', ' stroke-width="17"')) +
      group('m-oh', ellipse(600, 602, 44, 56, '#000') + ellipse(600, 632, 24, 16, '#d9657f', BARE)) +
      group('m-grin', path('M502 540 C570 562 640 550 688 524 C690 620 640 672 592 668 C545 660 515 610 502 540 Z', '#000') +
        teeth('M515 550 C575 568 635 558 678 538 L673 580 C625 598 570 598 532 585 Z') +
        path('M560 645 C585 615 635 615 650 642 C625 665 590 668 560 645 Z', '#d9657f', BARE)) +
      group('m-ee', path('M520 556 C570 566 625 560 668 544 C662 592 635 612 598 612 C560 610 535 590 520 556 Z', '#000') +
        teeth('M532 563 C575 572 620 567 655 556 L650 576 C615 586 570 587 543 578 Z')));
  }

  function headphonesBack() {
    var band = 'M205 420 C190 150 350 58 520 55 C660 55 765 130 800 240';
    return path(band, 'none', ' stroke-width="92"') + path(band, 'none', ' stroke="' + DARK + '" stroke-width="66"') +
      path('M768 224 L845 218 C885 228 920 330 926 420 C928 470 915 486 905 492 L836 522 C810 440 790 320 768 224 Z', DARK);
  }

  function headphoneFront() {
    return path('M152 370 L292 306 C345 300 396 440 394 560 C393 610 378 628 362 628 L214 636 Z', DARK) +
      ellipse(188, 503, 52, 135, DARK, ' transform="rotate(-10 188 503)"');
  }

  function boater() {
    return group('rig-hat', '<g transform="rotate(-7 520 190)">' +
      ellipse(520, 196, 390, 62, STRAW) +
      path('M305 196 L322 2 C330 -40 710 -40 718 2 L735 196 C640 232 400 232 305 196 Z', STRAW) +
      path('M311 128 C400 160 640 160 729 128 L734 190 C640 228 400 228 306 190 Z', TEAL) +
      ellipse(520, 2, 196, 26, '#FBE7AC') +
      path('M180 205 Q240 222 300 228 M760 224 Q830 214 868 200 M372 40 L368 100 M460 50 L458 108 M580 50 L582 108 M668 40 L672 100', 'none', ' stroke="#C79A3C" stroke-width="9"') +
      '</g>');
  }

  function head() {
    return group('rig-head',
      headphonesBack() + face() + fringe() + eyes() +
      group('rig-brows', path('M388 362 C388 300 440 276 475 277 C508 278 532 292 546 313 M717 294 C722 268 745 256 770 258 C794 261 808 272 815 286')) +
      path('M650 502 C630 470 645 455 680 456 C720 452 732 474 718 498') +
      mouths() + path('M577 695 C602 728 655 726 677 680') +
      headphoneFront() + boater());
  }

  // Viewer's right: the gavel arm. It turns about the shoulder at 790,895.
  function armRight() {
    var handle = 'M975 800 L1178 505';
    return group('rig-arm-right',
      path('M845 892 C905 894 945 868 975 828 L1066 840 C1045 935 965 995 852 975 Z', SKIN) +
      path('M742 862 C792 888 830 894 856 890 L864 975 C862 1002 846 1016 828 1018 L778 992 Z', TEAL) +
      path(handle, 'none', ' stroke-width="62"') + path(handle, 'none', ' stroke="#E0A866" stroke-width="36"') +
      '<g transform="rotate(34 1195 482)">' +
        '<rect x="1070" y="418" width="250" height="128" rx="34" fill="' + WOOD + '"/>' +
        '<rect x="1108" y="418" width="30" height="128" fill="#F18D2B"/><rect x="1252" y="418" width="30" height="128" fill="#F18D2B"/></g>' +
      path('M970 778 C945 730 955 672 1000 668 C1025 650 1075 655 1088 690 C1105 720 1095 760 1070 782 Z', SKIN) +
      path('M990 700 Q1030 695 1062 712 M985 735 Q1025 732 1060 748') +
      path('M956 768 L1098 766 L1096 793 L958 783 Z', '#FFD200') +
      path('M958 783 L1096 793 L1094 818 L958 800 Z', '#E07000') +
      path('M958 800 L1094 818 L1092 843 L958 816 Z', '#C00000'));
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
      // the slanted reading top, with a lip along its low edge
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
    return '<svg class="fx-rig" viewBox="-75 -130 1730 2270" aria-hidden="true" focusable="false">' +
      '<g stroke="#000" stroke-width="13" stroke-linejoin="round" stroke-linecap="round">' +
      '<g class="rig-all">' + legs() + armLeft() + group('rig-torso', shirt()) +
      group('rig-hair', hair()) + head() + '</g>' +
      podium() + '<g class="rig-all">' + armRight() + '</g></g>' +
      // the dogs sit in front, on the floor below the podium
      dog('rig-dog', 'dog-max.png', -60, 1500, 600, 606) +
      dog('rig-dog second', 'dog-loulou.png', 940, 1650, 650, 474) + '</svg>';
  }

  root.fxAuctioneer = auctioneer;
})(window);
