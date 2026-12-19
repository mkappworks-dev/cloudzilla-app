// A tab strip or wide table that scrolls sideways on a narrow screen shows no scrollbar, so the current tab can sit
// off-screen and nothing says there is more. This scrolls a strip so it starts on a whole tab and shows its current
// one, and marks which edges can still scroll (data-scroll-more), which the stylesheet fades.
(function () {
  // The widths of the end fade and the start chevron in tailwind/input.css (nav[data-scroll-strip]).
  var END_FADE = 56;
  var START_CUE = 24;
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
    // A heatmap's month label cut by the start edge read as "ug"; a label hides until it is whole.
    var left = strip.getBoundingClientRect().left;
    strip.querySelectorAll('[data-strip-label]').forEach(function (l) {
      l.style.visibility = l.textContent.trim() && l.getBoundingClientRect().left < left - 0.5 ? 'hidden' : '';
    });
  }
  // The chevrons in tailwind/input.css are sticky flex items, which stop at the padding and take a gap.
  function measure(strip) {
    var cs = getComputedStyle(strip);
    strip.style.setProperty('--cz-strip-pad-start', cs.paddingInlineStart);
    strip.style.setProperty('--cz-strip-pad-end', cs.paddingInlineEnd);
    strip.style.setProperty('--cz-strip-gap', cs.columnGap === 'normal' ? '0px' : cs.columnGap);
  }
  function shown(el) {
    return el.getClientRects().length > 0;
  }
  // Hidden items (a sidebar-only heading, the state tabs a phone shows in a row of their own) and decorative dividers
  // are not tabs.
  function tabs(strip) {
    return Array.prototype.filter.call(strip.children, function (el) {
      return shown(el) && el.getAttribute('aria-hidden') !== 'true';
    });
  }
  function current(strip) {
    var all = strip.querySelectorAll('[aria-current="page"], [aria-pressed="true"]');
    for (var i = 0; i < all.length; i++) if (shown(all[i])) return all[i];
    return null;
  }
  function align(strip) {
    if (strip.dataset.scrollStrip === 'end') {
      strip.scrollLeft = strip.scrollWidth;
      measure(strip);
      mark(strip);
      return;
    }
    strip.style.paddingInlineEnd = '';
    var cur = current(strip);
    var max = strip.scrollWidth - strip.clientWidth;
    // A strip with nothing current (a wide table) keeps wherever the reader scrolled it.
    if (cur && max > 0) {
      var items = tabs(strip);
      var at = items.findIndex(function (el) { return el.contains(cur); });
      var s = strip.getBoundingClientRect();
      var gap = parseFloat(getComputedStyle(strip).columnGap) || 0;
      // Positions in the strip's scrolled content. A tab's start sits one gap and the start chevron before it, so the
      // chevron covers only the end of the tab before it.
      var left = function (el) { return el.getBoundingClientRect().left - s.left + strip.scrollLeft - gap; };
      var curRight = cur.getBoundingClientRect().right - s.left + strip.scrollLeft;
      var room = strip.clientWidth - (at < items.length - 1 ? END_FADE : 0);
      // The earliest whole-tab start that still shows the current tab clear of the end fade.
      var target = null;
      for (var j = 0; j <= at; j++) {
        var start = j === 0 ? 0 : Math.max(0, left(items[j]) - START_CUE);
        if (curRight - start <= room) { target = start; break; }
      }
      if (target === null) target = at > 0 ? Math.max(0, left(items[at]) - START_CUE) : 0;
      // Near the end the browser would clamp the scroll and start mid-tab, so the strip gets that much more room after
      // its last tab instead.
      // A start a pixel or two short of the end would leave the end chevron over the last tab.
      if (target > max - 3 && target < max) target = max;
      if (target > max) {
        var pad = parseFloat(getComputedStyle(strip).paddingInlineEnd) || 0;
        strip.style.paddingInlineEnd = pad + target - max + 'px';
      }
      strip.scrollLeft = target;
    }
    measure(strip);
    mark(strip);
  }
  function init(strip) {
    if (strip.dataset.scrollStripReady) return;
    strip.dataset.scrollStripReady = '1';
    align(strip);
    strip.addEventListener('scroll', function () { mark(strip); }, { passive: true });
  }
  function strips() {
    return document.querySelectorAll('[data-scroll-strip]');
  }
  function all() {
    strips().forEach(init);
  }
  // A phone's address bar showing or hiding resizes only the height; that must not undo the reader's own scrolling.
  var lastWidth = window.innerWidth;
  window.addEventListener('resize', function () {
    if (window.innerWidth === lastWidth) return;
    lastWidth = window.innerWidth;
    strips().forEach(align);
  });
  document.addEventListener('htmx:after:settle', all);
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', all);
  else all();
  // The web font swaps in after the first alignment and widens every label, which left strips starting mid-word.
  if (document.fonts && document.fonts.ready) {
    document.fonts.ready.then(function () { strips().forEach(align); });
  }
  window.czScrollStrips = all;
  // For a strip whose current item changes in place, or that was hidden when the page loaded.
  window.czScrollStripCenter = function (strip) {
    if (strip) align(strip);
  };
})();
