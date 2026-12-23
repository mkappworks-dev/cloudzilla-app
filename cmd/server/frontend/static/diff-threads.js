// The Files tab renders each review thread and comment slot once, in the unified table, and this moves them to whichever
// layout is on screen. Rendering them in both would duplicate the ids htmx swaps by, and lose a draft on switching.
(function () {
  if (window.czDiffThreads) return;
  window.czDiffThreads = true;
  var root = null;
  // Below this width input.css shows the unified diff whatever the toggle says.
  var wide = matchMedia('(width >= 48rem)');

  // Crossing the breakpoint hides the old table, and so blurs the field being typed in, before the change event runs.
  var field = null;
  document.addEventListener('focusin', function (e) { field = e.target.closest('#diff-root') && e.target; });
  document.addEventListener('focusout', function (e) { if (e.target.checkVisibility()) field = null; });

  function move(from, to) {
    var rows = from.querySelectorAll('tr[data-line]');
    if (!rows.length) return;
    var hosts = {};
    to.querySelectorAll('tr[data-lines]').forEach(function (tr) {
      tr.dataset.lines.split(' ').forEach(function (key) { hosts[key] = tr; });
    });
    var last = new Map();
    rows.forEach(function (row) {
      var host = hosts[row.dataset.line];
      if (!host) return;
      (last.get(host) || host).after(row);
      last.set(host, row);
    });
  }

  function place() {
    if (!root) return;
    var split = root.dataset.view === 'split' && wide.matches;
    root.querySelectorAll('.diff-file').forEach(function (file) {
      var unified = file.querySelector('.diff-unified');
      var side = file.querySelector('.diff-split');
      if (!unified || !side) return;
      if (split) move(unified, side);
      else move(side, unified);
      // The server renders these rows for the unified table's three columns.
      side.querySelectorAll('tr[data-line] > td').forEach(function (td) { td.colSpan = 4; });
      unified.querySelectorAll('tr[data-line] > td').forEach(function (td) { td.colSpan = 3; });
    });
    document.dispatchEvent(new Event('threads:placed'));
  }

  var layout = new MutationObserver(place);
  function run() {
    var found = document.getElementById('diff-root');
    if (found !== root) {
      layout.disconnect();
      root = found;
      if (root) layout.observe(root, { attributes: true, attributeFilter: ['data-view'] });
    }
    place();
  }
  wide.addEventListener('change', function () {
    place();
    if (field && document.activeElement === document.body) field.focus({ preventScroll: true });
  });
  document.addEventListener('htmx:after:swap', run);
  run();
})();
