// A filter menu's panel hangs from the right edge of its trigger, which suits a trigger at the right of a filter bar.
// When the bar wraps, a trigger lands at the left edge and the panel would open off-screen, so it hangs from the left
// edge instead (and the other way round).
(function () {
  var MARGIN = 8;
  function fit(d) {
    if (!(d instanceof HTMLDetailsElement) || !d.open) return;
    var panel = d.querySelector(':scope > .absolute.top-full');
    if (!panel) return;
    panel.style.left = '';
    panel.style.right = '';
    var r = panel.getBoundingClientRect();
    if (r.left < MARGIN) {
      panel.style.left = '0';
      panel.style.right = 'auto';
    } else if (r.right > document.documentElement.clientWidth - MARGIN) {
      panel.style.left = 'auto';
      panel.style.right = '0';
    }
  }
  document.addEventListener('toggle', function (e) { fit(e.target); }, true);
  // One rendered open may have fired its toggle before this script ran.
  document.querySelectorAll('details[open]').forEach(fit);
})();
