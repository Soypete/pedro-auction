'use strict';
// The live link to the server: the event stream, the banner when it drops, a
// quick reconnect when the phone wakes up, and the screen wake lock.
(function () {
  if (DEMO) { startDemo(); return; }

  var QUIET_LIMIT = 12000; // the server pings every 5 s
  var RETRY = 1000;
  var source = null;
  var lastHeard = 0;
  var retryTimer = null;

  function banner(text) {
    $('conn-banner').textContent = text;
    $('conn-banner').classList.toggle('hidden', !text);
  }

  function connect() {
    clearTimeout(retryTimer);
    if (source) source.close();
    lastHeard = Date.now();
    var es = source = new EventSource('/api/host/events');
    es.onmessage = function (e) {
      alive();
      window.auctionApplyState(JSON.parse(e.data));
    };
    es.addEventListener('ping', alive);
    es.addEventListener('heard', function (e) {
      alive();
      window.auctionHeard(JSON.parse(e.data));
    });
    es.onerror = function () {
      es.close();
      lost();
    };
  }

  function alive() {
    lastHeard = Date.now();
    banner('');
  }

  // lost shows why the link is down and tries again.
  function lost() {
    banner('Connection lost \u2014 reconnecting\u2026');
    clearTimeout(retryTimer);
    retryTimer = setTimeout(function () {
      connect();
      fetch('/host', { method: 'HEAD', cache: 'no-store' }).then(function (res) {
        if (res.status === 403) banner('This phone is logged out \u2014 scan the code on the laptop again');
      }).catch(function () {});
    }, RETRY);
  }

  setInterval(function () {
    if (!document.hidden && Date.now() - lastHeard > QUIET_LIMIT) {
      lost();
      lastHeard = Date.now();
    }
  }, 1000);

  // A phone that slept may hold a dead stream that still looks open.
  function wake() {
    if (document.hidden) return;
    connect();
    keepScreenOn();
  }
  document.addEventListener('visibilitychange', wake);
  window.addEventListener('pageshow', function (e) { if (e.persisted) wake(); });
  window.addEventListener('online', wake);
  window.addEventListener('offline', lost);

  // Only offered on https and localhost; without it the page works the same.
  var lock = null;
  function keepScreenOn() {
    if (!navigator.wakeLock || (lock && !lock.released)) return;
    navigator.wakeLock.request('screen').then(function (l) { lock = l; }).catch(function () {});
  }
  document.addEventListener('click', keepScreenOn);

  connect();
  keepScreenOn();

  function startDemo() {
    var el = document.createElement('script');
    el.src = '/static/demo.js';
    document.head.appendChild(el);
  }
})();
