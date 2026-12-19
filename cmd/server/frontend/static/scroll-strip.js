// A tab strip or wide table that scrolls sideways on a narrow screen shows no scrollbar, so the current tab can sit
// off-screen and nothing says there is more. This brings a strip's current tab into view once and marks which edges
// can still scroll (data-scroll-more), which the stylesheet fades.
(function () {
  // The width of the edge fade in tailwind/input.css ([data-scroll-more]).
  var FADE = 40;
  function mark(strip) {
    var more = [];
    // A strip that only scrolls below a breakpoint can still overflow visibly above it (a month label past the grid).
    if (getComputedStyle(strip).overflowX === 'visible') {
      strip.removeAttribute('data-scroll-more');
      return;
    }
    if (strip.scrollLeft > 1) more.push('start');
    if (strip.scrollLeft + strip.clientWidth < strip.scrollWidth - 1) more.push('end');
    if (more.length) strip.setAttribute('data-scroll-more', more.join(' '));
    else strip.removeAttribute('data-scroll-more');
  }
  // Hidden items (a sidebar-only heading) and decorative dividers are not tabs.
  function tabBefore(el) {
    el = el.previousElementSibling;
    while (el && (!el.getClientRects().length || el.getAttribute('aria-hidden') === 'true')) el = el.previousElementSibling;
    return el;
  }
  function center(strip) {
    if (strip.dataset.scrollStrip === 'end') {
      strip.scrollLeft = strip.scrollWidth;
      mark(strip);
      return;
    }
    var cur = strip.querySelector('[aria-current="page"], [aria-pressed="true"]');
    if (cur && strip.scrollWidth > strip.clientWidth) {
      // The previous tab starts whole just past the start fade, so the strip never opens mid-word (centring the
      // current tab did). This scrolls the strip only: scrollIntoView would also move the page.
      var item = cur;
      while (item.parentElement && item.parentElement !== strip) item = item.parentElement;
      var prev = tabBefore(item);
      var s = strip.getBoundingClientRect(), c = cur.getBoundingClientRect();
      var delta = prev && tabBefore(prev) ? prev.getBoundingClientRect().left - s.left - FADE : -strip.scrollLeft;
      // A wide current tab still has to fit: keep its end clear of the end fade.
      if (c.right - delta > s.right - FADE) delta = c.right - s.right + FADE;
      strip.scrollLeft += delta;
    }
    mark(strip);
  }
  function init(strip) {
    if (strip.dataset.scrollStripReady) return;
    strip.dataset.scrollStripReady = '1';
    center(strip);
    strip.addEventListener('scroll', function () { mark(strip); }, { passive: true });
  }
  function all() {
    document.querySelectorAll('[data-scroll-strip]').forEach(init);
  }
  window.addEventListener('resize', function () {
    document.querySelectorAll('[data-scroll-strip]').forEach(mark);
  });
  document.addEventListener('htmx:after:settle', all);
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', all);
  else all();
  window.czScrollStrips = all;
  // For a strip whose current item changes in place, or that was hidden when the page loaded.
  window.czScrollStripCenter = function (strip) {
    if (strip) center(strip);
  };
})();
