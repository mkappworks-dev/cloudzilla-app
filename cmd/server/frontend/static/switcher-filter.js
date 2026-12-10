(function () {
  // Mirrors switcherLimit in layout.templ.
  var LIMIT = 8;

  function applyFilter(field) {
    var panel = field.closest('[role=menu]');
    var t = field.value.trim().toLowerCase();
    var shown = 0;
    var hits = 0;
    panel.querySelectorAll('[data-switcher-item]').forEach(function (a) {
      var match = a.dataset.name.toLowerCase().indexOf(t) !== -1;
      if (match) hits++;
      var show = match && shown < LIMIT;
      if (show) shown++;
      a.classList.toggle('hidden', !show);
    });
    panel.querySelector('[data-switcher-empty]').classList.toggle('hidden', hits > 0);
    var all = panel.querySelector('[data-switcher-all]');
    var text = all.querySelector('[data-switcher-all-text]') || all;
    text.textContent = t ? (hits === 1 ? 'View 1 match' : 'View all ' + hits + ' matches') : all.dataset.label;
    if (all.dataset.base) all.href = all.dataset.base + (t ? '&q=' + encodeURIComponent(t) : '');
  }

  document.addEventListener('input', function (e) {
    if (e.target.matches && e.target.matches('[data-switcher-filter]')) applyFilter(e.target);
  });

  // Capture phase: Escape in a non-empty field must clear it before the dropdown's window-level Escape closes it.
  document.addEventListener(
    'keydown',
    function (e) {
      var panel = e.target.closest && e.target.closest('[role=menu]');
      var field = panel && panel.querySelector('[data-switcher-filter]');
      if (!field) return;
      var els = Array.prototype.filter.call(
        panel.querySelectorAll('[data-switcher-filter], a[role=menuitem]'),
        function (x) {
          return !x.classList.contains('hidden');
        },
      );
      if (e.key === 'Escape' && e.target === field && field.value) {
        e.preventDefault();
        e.stopPropagation();
        field.value = '';
        applyFilter(field);
      } else if (e.key === 'Enter' && e.target === field && els[1]) {
        e.preventDefault();
        els[1].click();
      } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        var i = els.indexOf(document.activeElement);
        els[(i + (e.key === 'ArrowDown' ? 1 : -1) + els.length) % els.length].focus();
      }
    },
    true,
  );
})();
