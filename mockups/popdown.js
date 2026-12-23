/* A dialog that opens under the button that was clicked, or as a bottom sheet below `lg`: the "Add comment" and
   "Review changes" boxes. */
window.czPopdown = function (panel, opener, on) {
  var MIN = 280;
  var small = matchMedia('(max-width: 1023.98px)');
  var button = null, above = false;
  panel.className = 'fixed inset-auto z-[89] m-0 max-w-none overflow-y-auto overscroll-contain rounded-xl border border-border-strong bg-card p-0 text-foreground shadow-2xl backdrop:bg-black/50 ' +
    'transition duration-150 starting:open:opacity-0 starting:open:-translate-y-1 motion-reduce:transition-none ' +
    'max-lg:inset-x-0 max-lg:bottom-0 max-lg:mx-auto max-lg:w-full max-lg:max-w-[40rem] max-lg:max-h-[85dvh] max-lg:rounded-b-none max-lg:border-b-0 max-lg:duration-200 max-lg:starting:open:opacity-100 max-lg:starting:open:translate-y-full ' + panel.className;

  function place(keepSide) {
    var scrolled = panel.scrollTop;
    panel.style.cssText = '';
    if (small.matches) return;
    var r = button.getBoundingClientRect();
    var height = panel.offsetHeight, below = innerHeight - r.bottom - 16;
    if (!keepSide) above = below < Math.min(height, MIN) && r.top - 16 > below;
    var room = above ? r.top - 16 : below;
    panel.style.maxHeight = Math.min(innerHeight - 16, Math.max(room, MIN)) + 'px';
    panel.scrollTop = scrolled;
    height = panel.offsetHeight;
    panel.style.top = Math.max(8, Math.min(above ? r.top - 8 - height : r.bottom + 8, innerHeight - height - 8)) + 'px';
    panel.style.left = Math.max(8, Math.min(r.right - panel.offsetWidth, innerWidth - panel.offsetWidth - 8)) + 'px';
  }
  function open(from) {
    button = from;
    if (!panel.open) { if (small.matches) panel.showModal(); else panel.show(); }
    button.setAttribute('aria-expanded', 'true');
    place();
    on.open();
  }

  document.querySelectorAll(opener).forEach(function (b) { b.setAttribute('aria-haspopup', 'dialog'); b.setAttribute('aria-expanded', 'false'); });
  document.addEventListener('click', function (e) {
    var from = e.target.closest(opener);
    if (from) { if (panel.open) panel.close(); else open(from); }
    if (e.target === panel || (panel.contains(e.target) && e.target.closest('[data-popdown-close]'))) panel.close();
  });
  document.addEventListener('pointerdown', function (e) {
    if (panel.open && !small.matches && !panel.contains(e.target) && !e.target.closest(opener)) panel.close();
  });
  // Only showModal() closes on Escape by itself.
  panel.addEventListener('keydown', function (e) { if (e.key === 'Escape') panel.close(); });
  panel.addEventListener('close', function () { button.setAttribute('aria-expanded', 'false'); on.close(); });
  addEventListener('resize', function () { if (panel.open) place(); });
  // Choosing the side again would make the box jump over its button while the page scrolls.
  addEventListener('scroll', function () { if (panel.open) place(true); });
  small.addEventListener('change', function () { if (panel.open) { var from = button; panel.close(); open(from); } });
};
