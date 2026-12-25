/* Sound effects: our own small WAV files in ../sfx (synthesised, no licences).
 *   window.sfx.play(name, delayMs)   knock boom coins fanfare pop tick
 *   window.sfx.quiet(true)           the mute button or the phone's switch
 * Browsers allow sound after one tap on the page ("Tap for sound" does it).
 * A missing file or a refused play() is silence, never an error. */
(function () {
  'use strict';
  var DIR = ((document.currentScript || {}).src || '/static/fx/sfx.js').replace(/fx\/sfx\.js.*$/, 'sfx/');
  var quiet = false, playing = [], timers = [];
  function start(name) {
    if (quiet) return;
    try {
      var a = new Audio(DIR + name + '.wav');
      playing.push(a);
      a.onended = a.onerror = function () { playing.splice(playing.indexOf(a), 1); };
      var p = a.play();
      if (p) p.catch(function () {});
    } catch (e) {}
  }
  window.sfx = {
    play: function (name, delay) { timers.push(setTimeout(function () { start(name); }, delay || 0)); },
    quiet: function (on) {
      quiet = !!on;
      if (!quiet) return;
      timers.forEach(clearTimeout);
      timers = [];
      playing.splice(0).forEach(function (a) { a.pause(); });
    }
  };
})();
