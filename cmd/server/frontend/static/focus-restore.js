// A swap that replaces the focused element drops focus to <body>, and keyboard and screen-reader users lose their
// place. After such a swap, focus moves to the new element with the same id or data-focus-key, else to the selector in
// the trigger's data-focus-after, else to the control at the same position in the swapped region.
(function () {
  // Disabled controls count: htmx-busy.js has disabled the trigger by the time its position is taken.
  var FOCUSABLE = 'a[href], button, input:not([type=hidden]), select, textarea, [tabindex]:not([tabindex="-1"])';
  var pending = new WeakMap();

  function visible(el) {
    return el.getClientRects().length > 0;
  }
  function controls(region) {
    return Array.prototype.filter.call(region.querySelectorAll(FOCUSABLE), visible);
  }
  function element(target) {
    return typeof target === 'string' ? document.querySelector(target) : target;
  }
  function lost() {
    var a = document.activeElement;
    return !a || a === document.body || !a.isConnected;
  }

  var focusedAt = new WeakMap();

  // Capture runs ahead of htmx-busy.js, whose disabling of the trigger blurs it before the swap.
  document.addEventListener('htmx:before:request', function (e) {
    var a = document.activeElement;
    if (e.detail && e.detail.ctx && a && a !== document.body) focusedAt.set(e.detail.ctx, a);
  }, true);

  document.addEventListener('htmx:before:swap', function (e) {
    var ctx = e.detail && e.detail.ctx;
    var a = document.activeElement;
    if (!a || a === document.body) a = ctx && focusedAt.get(ctx);
    if (!a) return;
    var region = null;
    ((e.detail && e.detail.tasks) || []).forEach(function (t) {
      var el = element(t.target);
      if (el && el.contains(a)) region = el;
    });
    if (!region || !ctx) return;
    var src = e.target.closest && e.target.closest('[data-focus-after]');
    pending.set(ctx, {
      id: a.id,
      key: a.getAttribute('data-focus-key'),
      after: src && src.getAttribute('data-focus-after'),
      region: region.id,
      index: controls(region).indexOf(a),
    });
  });

  document.addEventListener('htmx:after:swap', function (e) {
    var p = e.detail && e.detail.ctx && pending.get(e.detail.ctx);
    if (!p || !lost()) return;
    var to = (p.id && document.getElementById(p.id))
      || (p.key && document.querySelector('[data-focus-key="' + CSS.escape(p.key) + '"]'))
      || (p.after && document.querySelector(p.after));
    if (!to && p.region && p.index >= 0) {
      var region = document.getElementById(p.region);
      var list = region ? controls(region) : [];
      to = list[Math.min(p.index, list.length - 1)];
    }
    if (!to || !to.isConnected || to.disabled) return;
    if (!to.matches(FOCUSABLE) && !to.hasAttribute('tabindex')) to.setAttribute('tabindex', '-1');
    to.focus({ preventScroll: true });
  });
})();
