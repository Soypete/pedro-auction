'use strict';
// Candy confetti and coins on one click-through canvas. Every frame it erases
// whatever landed on text, so an effect can never cover words.
(function (root) {
  var COLORS = ['#00CFFF', '#00C89A', '#26ABE7', '#B2499A', '#F18D2B', '#ffffff'];
  var RAINBOW = ['#E25555', '#F18D2B', '#FFD166', '#00C89A', '#00CFFF', '#B2499A', '#ffffff'];
  var TEXT = '.fx-text'; // the page marks its words with this class
  var MAX = 800;

  var canvas = null, ctx = null, parts = [], frame = 0, last = 0;

  function reduced() { return !!(root.matchMedia && root.matchMedia('(prefers-reduced-motion: reduce)').matches); }

  function ensure() {
    if (canvas) return true;
    canvas = document.createElement('canvas');
    canvas.className = 'fx-particles';
    canvas.setAttribute('aria-hidden', 'true');
    document.body.appendChild(canvas);
    ctx = canvas.getContext('2d');
    return !!ctx;
  }

  function keepClear() {
    var els = document.querySelectorAll(TEXT);
    for (var i = 0; i < els.length; i++) {
      var r = els[i].getBoundingClientRect();
      if (r.width && r.height) ctx.clearRect(r.left - 8, r.top - 6, r.width + 16, r.height + 12);
    }
  }

  function draw(p) {
    ctx.save();
    ctx.translate(p.x, p.y);
    ctx.rotate(p.a);
    ctx.fillStyle = p.color;
    ctx.beginPath();
    if (p.kind === 'coin') {
      ctx.scale(Math.max(0.25, Math.abs(Math.cos(p.a * 1.5))), 1);
      ctx.arc(0, 0, p.r, 0, 7);
      ctx.fill();
      ctx.lineWidth = 3;
      ctx.strokeStyle = '#c98a1c';
      ctx.stroke();
    } else if (p.kind === 'sprinkle') {   // a small rounded rod
      ctx.lineCap = 'round'; ctx.lineWidth = p.r * 0.8; ctx.strokeStyle = p.color;
      ctx.moveTo(-p.r, 0); ctx.lineTo(p.r, 0); ctx.stroke();
    } else if (p.kind === 'sweet') {
      ctx.arc(0, 0, p.r * 0.75, 0, 7);
      ctx.moveTo(p.r * 0.6, 0); ctx.lineTo(p.r * 1.5, -p.r * 0.6); ctx.lineTo(p.r * 1.5, p.r * 0.6);
      ctx.moveTo(-p.r * 0.6, 0); ctx.lineTo(-p.r * 1.5, -p.r * 0.6); ctx.lineTo(-p.r * 1.5, p.r * 0.6);
      ctx.fill();
    } else {
      ctx.fillRect(-p.r, -p.r * 0.45, p.r * 2, p.r * 0.9);
    }
    ctx.restore();
  }

  function tick(now) {
    frame = 0;
    try {
      var dt = Math.min(0.05, (now - last) / 1000 || 0.016);
      last = now;
      if (canvas.width !== root.innerWidth || canvas.height !== root.innerHeight) {
        canvas.width = root.innerWidth;
        canvas.height = root.innerHeight;
      }
      ctx.clearRect(0, 0, canvas.width, canvas.height);
      parts = parts.filter(function (p) {
        p.life -= dt;
        p.vy += p.g * dt;
        p.vx *= 1 - 0.9 * dt;
        p.x += p.vx * dt;
        p.y += p.vy * dt;
        p.a += p.spin * dt;
        if (p.life <= 0 || p.y > canvas.height + 40) return false;
        draw(p);
        return true;
      });
      keepClear();
      schedule();
    } catch (err) {
      clear();
      if (root.console) console.warn('fx particles:', err);
    }
  }
  function schedule() {
    if (!frame && parts.length) frame = root.requestAnimationFrame(tick);
  }

  // burst('candy'|'coin', x, y, count) throws pieces up and out from a point.
  // 'sprinkle' shoots towards `aim` (radians) in a tighter, faster jet.
  function burst(kind, x, y, count, aim) {
    if (reduced() || !ensure()) return;
    var unit = root.innerHeight / 100;
    for (var i = 0; i < count && parts.length < MAX; i++) {
      var jet = kind === 'sprinkle';
      var angle = (jet ? aim : -Math.PI / 2) + (Math.random() - 0.5) * (jet ? 0.8 : 2.6);
      var speed = unit * (jet ? 70 + Math.random() * 110 : 40 + Math.random() * 80);
      parts.push({
        kind: jet ? 'sprinkle' : kind === 'coin' ? 'coin' : (i % 3 ? 'paper' : 'sweet'),
        color: kind === 'coin' ? '#ffd166' : jet ? RAINBOW[i % RAINBOW.length] : COLORS[i % COLORS.length],
        x: x, y: y, vx: Math.cos(angle) * speed, vy: Math.sin(angle) * speed, g: unit * 75,
        r: unit * (kind === 'coin' ? 1.8 : 1.1 + Math.random() * 0.8),
        a: Math.random() * 6, spin: (Math.random() - 0.5) * 9, life: 3.2 + Math.random()
      });
    }
    last = root.performance.now();
    schedule();
  }
  function clear() {
    parts = [];
    if (frame) { root.cancelAnimationFrame(frame); frame = 0; }
    if (ctx) ctx.clearRect(0, 0, canvas.width, canvas.height);
  }

  root.fxParticles = { burst: burst, clear: clear };
})(window);
