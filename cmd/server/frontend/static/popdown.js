// Opens the dialog a [data-popdown-open] button names, under that button or as a bottom sheet below lg.
(function () {
  if (window.czPopdown) return;
  window.czPopdown = true;
  var MIN = 280, EDGE = 8;
  var small = matchMedia('(max-width: 1023.98px)');
  var panel = null, button = null, above = false, sheet = false;
  // The close event comes after the next box may have opened, so each box remembers its own button.
  var openers = new WeakMap();

  function opened() { return !!panel && panel.isConnected && panel.open; }

  function place(keepSide) {
    var scrolled = panel.scrollTop;
    panel.style.cssText = '';
    if (sheet || !button.isConnected) return;
    var r = button.getBoundingClientRect();
    var height = panel.offsetHeight, below = innerHeight - r.bottom - 2 * EDGE, over = r.top - 2 * EDGE;
    if (!keepSide) above = below < Math.min(height, MIN) && over > below;
    panel.style.maxHeight = Math.min(innerHeight - 2 * EDGE, Math.max(above ? over : below, MIN)) + 'px';
    height = panel.offsetHeight;
    var top = above ? r.top - EDGE - height : r.bottom + EDGE;
    panel.style.top = Math.max(EDGE, Math.min(top, innerHeight - height - EDGE)) + 'px';
    panel.style.left = Math.max(EDGE, Math.min(r.right - panel.offsetWidth, innerWidth - panel.offsetWidth - EDGE)) + 'px';
    panel.scrollTop = scrolled;
  }

  function show() {
    sheet = small.matches;
    if (sheet) panel.showModal(); else panel.show();
    button.setAttribute('aria-expanded', 'true');
    place();
  }

  function open(from) {
    var next = document.getElementById(from.dataset.popdownOpen);
    if (!next) return;
    if (opened()) close();
    panel = next;
    button = from;
    openers.set(panel, from);
    show();
    var write = panel.querySelector('[data-md-tab="write"]');
    if (write) write.click();
    var field = panel.querySelector('textarea');
    if (field) field.focus({ preventScroll: true });
    panel.dispatchEvent(new CustomEvent('popdown:open', { bubbles: true }));
  }

  function close() { panel.close(); }

  function outside(e) {
    var r = panel.getBoundingClientRect();
    return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
  }

  document.addEventListener('click', function (e) {
    var from = e.target.closest('[data-popdown-open]');
    if (from) {
      if (opened() && button === from) close(); else open(from);
      return;
    }
    if (!opened()) return;
    if (e.target.closest('[data-popdown-close]') && panel.contains(e.target)) close();
    // A click on a modal dialog's backdrop is reported on the dialog itself.
    else if (sheet && e.target === panel && outside(e)) close();
  });
  document.addEventListener('pointerdown', function (e) {
    if (!opened() || sheet || panel.contains(e.target)) return;
    // A confirmation raised from the box opens over it, and answering that must not close the box.
    if (e.target.closest('[data-popdown-open], dialog:modal, #toast-root')) return;
    close();
  });
  // On window, so that a menu inside the box, whose own listener is on document, takes its Escape first. Only
  // showModal() closes on Escape by itself.
  window.addEventListener('keydown', function (e) {
    if (e.key !== 'Escape' || e.defaultPrevented || !opened() || sheet) return;
    if (document.querySelector('dialog:modal') || panel.querySelector(':popover-open')) return;
    close();
  });
  // close doesn't bubble.
  document.addEventListener('close', function (e) {
    var box = e.target, from = openers.get(box);
    if (!from || box.open) return;
    from.setAttribute('aria-expanded', 'false');
    var a = document.activeElement;
    if (from.isConnected && (!a || a === document.body || box.contains(a))) from.focus({ preventScroll: true });
    box.dispatchEvent(new CustomEvent('popdown:close', { bubbles: true }));
  }, true);

  function fail(box, message) {
    var slot = box.querySelector('[data-popdown-error]');
    if (slot) { slot.textContent = message; slot.hidden = !message; }
    return !!slot && box.open;
  }
  function boxOf(e) {
    var source = e.detail && e.detail.ctx && e.detail.ctx.sourceElement;
    var box = source && source.closest('dialog');
    return box && document.querySelector('[data-popdown-open="' + box.id + '"]') ? box : null;
  }
  // Captured, because the layout shows a failed request as a toast, which the bottom sheet's backdrop would cover.
  document.addEventListener('htmx:after:request', function (e) {
    var box = boxOf(e), ctx = e.detail && e.detail.ctx;
    if (!box) return;
    if (ctx.response.status < 400) { fail(box, ''); return; }
    var message = '';
    try { message = JSON.parse(ctx.text).error; } catch (err) {}
    if (fail(box, message || 'That didn’t work (HTTP ' + ctx.response.status + '). Try again.')) e.preventDefault();
  }, true);
  document.addEventListener('htmx:error', function (e) {
    var box = boxOf(e);
    if (!box || e.detail.ctx.response) return;
    if (fail(box, 'That didn’t reach the server. Check your connection and try again.')) e.stopPropagation();
  }, true);
  document.addEventListener('input', function (e) {
    var box = e.target.closest('dialog');
    if (box) fail(box, '');
  });

  window.addEventListener('resize', function () { if (opened()) place(); });
  // Choosing the side again would make the box jump over its button while the page scrolls.
  window.addEventListener('scroll', function () { if (opened()) place(true); }, { passive: true });
  small.addEventListener('change', function () {
    if (!opened()) return;
    var field = panel.contains(document.activeElement) && document.activeElement;
    close();
    show();
    if (field) field.focus({ preventScroll: true });
  });
})();
