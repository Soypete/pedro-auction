'use strict';
// TV side of Ask Pedro: tells the laptop when the auctioneer stops talking, so
// that the listening time starts after the clip. PedroBot shows that he listens.
(function () {
  var listening = false;
  function report() {
    if (!listening) return;
    fetch('/api/room/speaking?on=' + (window.auctionSpeaking ? 1 : 0), { method: 'POST' }).catch(function () {});
  }
  var stream = window.auctionRoomStream;
  if (!stream || /[?&]demo=1/.test(location.search)) return;
  stream.addEventListener('pedro', function (e) {
    var pedro = JSON.parse(e.data);
    listening = pedro.listening;
    if (window.pedro) window.pedro.set(listening ? 'listening' : pedro.thinking ? 'thinking' : 'idle');
    if (window.auctionSpeaking) report();
  });
  window.addEventListener('auction-speaking', report);
})();
