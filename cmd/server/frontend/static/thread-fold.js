(function () {
  if (window.czThreadFold) { window.czThreadFold.start(); return; }
  var floating = null;
  var pressed = null;
  var folding = false;
  var hidden = new Set();
  var sheet = matchMedia('(width < 64rem)');
  var TOP = 66;

  function el(id) { return document.getElementById(id); }
  function root() { return el('diff-files-outline') && el('diff-root'); }
  function rows() { return Array.from(root().querySelectorAll('table:not([data-file-threads]) tr[data-thread]')); }
  function onLine(row) { return !row.closest('[data-file-threads]'); }
  function place(row) { return (row.dataset.place.indexOf('-') < 0 ? 'line ' : 'lines ') + row.dataset.place; }
  function fold(row, folded) {
    row.hidden = folded;
    if (folded) hidden.add(row.id); else hidden.delete(row.id);
    markers();
  }
  function markerOnScreen(row) {
    return Array.from(root().querySelectorAll('[data-thread-marker="' + row.id + '"]')).find(function (m) { return m.checkVisibility(); });
  }

  function markers() {
    var stale = new Set(root().querySelectorAll('[data-thread-marker]'));
    var taken = new Map();
    rows().forEach(function (row) {
      var d = row.dataset, count = +d.comments, folded = row.hidden || !!floating && floating.row === row;
      row.closest('.diff-file').querySelectorAll('tr[data-lines~="' + d.line + '"]').forEach(function (line) {
        var cell = line.cells[!line.closest('.diff-split') ? 1 : d.line.indexOf('left') === 0 ? 0 : 2];
        var m = cell.querySelector('[data-thread-marker="' + row.id + '"]');
        if (!m) {
          m = el('thread-marker').content.firstElementChild.cloneNode(true);
          m.dataset.threadMarker = row.id;
          cell.append(m);
        }
        stale.delete(m);
        var nth = taken.get(cell) || 0;
        taken.set(cell, nth + 1);
        m.style.right = nth ? (folded ? 30 * nth - 4 : 18 * nth - 10) + 'px' : '';
        m.toggleAttribute('data-folded', folded);
        m.toggleAttribute('data-done', d.thread === 'resolved');
        m.toggleAttribute('data-floating', !!floating && floating.row === row);
        m.querySelector('[data-open-icon]').toggleAttribute('hidden', !folded || d.thread === 'resolved');
        m.querySelector('[data-done-icon]').toggleAttribute('hidden', !folded || d.thread !== 'resolved');
        m.querySelector('[data-n]').textContent = count;
        m.setAttribute('aria-expanded', !row.hidden);
        m.setAttribute('aria-label', count + (count === 1 ? ' comment' : ' comments') + ' on ' + place(row) + ', '
          + (d.thread === 'open' ? 'unresolved' : d.thread));
      });
    });
    stale.forEach(function (m) { m.remove(); });
  }

  function float(row) {
    if (floating) close(false);
    var cell = row.cells[0], box = el('thread-float').content.firstElementChild.cloneNode(true);
    var title = place(row).replace('l', 'L');
    box.setAttribute('aria-label', 'Conversation on ' + place(row));
    box.querySelector('[data-float-line]').textContent = title;
    box.querySelector('[data-float-path]').textContent = row.dataset.path;
    var content = Array.from(cell.childNodes);
    cell.append(box);
    box.lastElementChild.append.apply(box.lastElementChild, content);
    row.hidden = false;
    if (window.Alpine) window.Alpine.$data(row).open = true;

    var below = null;
    function position() {
      if (!row.isConnected) return;
      var marker = markerOnScreen(row);
      if (!marker) { if (floating && floating.box === box) close(false); return; }
      if (sheet.matches) { box.style.cssText = ''; return; }
      var line = marker.closest('tr').getBoundingClientRect(), diff = row.closest('.diff-file').getBoundingClientRect();
      var under = innerHeight - 8 - (line.bottom + 6), over = line.top - 6 - TOP;
      if (below === null || (below ? under : over) < 240) below = under >= 340 || under >= over;
      box.style.maxHeight = Math.min(544, Math.max(240, below ? under : over)) + 'px';
      var top = below ? line.bottom + 6 : line.top - 6 - box.offsetHeight;
      box.style.top = Math.max(TOP, Math.min(top, innerHeight - 8 - box.offsetHeight)) + 'px';
      box.style.left = Math.max(8, Math.min(marker.closest('td').getBoundingClientRect().left + 8, diff.right - box.offsetWidth)) + 'px';
    }
    var grown = new ResizeObserver(position);
    floating = {
      row: row, box: box, position: position, resolved: row.dataset.thread === 'resolved',
      stop: function () {
        grown.disconnect();
        removeEventListener('scroll', position, true);
        removeEventListener('resize', position);
        if (root()) root().style.paddingBottom = '';
      },
    };
    box.addEventListener('toggle', function () {
      if (!floating || floating.box !== box || box.matches(':popover-open')) return;
      var dialog = document.querySelector('dialog:modal');
      if (!dialog) return close(false);
      dialog.addEventListener('close', function () {
        if (!floating || floating.box !== box || !box.isConnected) return;
        box.showPopover();
        if (document.activeElement === document.body) box.focus({ preventScroll: true });
      }, { once: true });
    });
    markers();
    box.showPopover();
    position();
    grown.observe(box.querySelector('[data-thread-card]'));
    addEventListener('scroll', position, true);
    addEventListener('resize', position);
    if (sheet.matches) setTimeout(function () { if (floating && floating.box === box) uncover(row, box); }, 50);
  }

  function uncover(row, box) {
    var marker = markerOnScreen(row);
    if (!marker) return;
    root().style.paddingBottom = box.offsetHeight + 'px';
    var hid = marker.closest('tr').getBoundingClientRect().bottom - (box.getBoundingClientRect().top - 24);
    if (hid > 0) scrollBy(0, hid);
  }

  function close(show) {
    var f = floating, cell = f.row.cells[0], inside = f.box.contains(document.activeElement);
    floating = null;
    f.stop();
    if (f.box.matches(':popover-open')) f.box.hidePopover();
    cell.append.apply(cell, Array.from(f.box.lastElementChild.childNodes));
    f.box.remove();
    fold(f.row, !show);
    if (inside || document.activeElement === document.body) refocus(f.row);
  }

  function refocus(row) {
    var marker = markerOnScreen(row);
    if (marker) marker.focus({ preventScroll: true });
  }

  function show(row) {
    if (floating && floating.row === row) return;
    if (floating) close(false);
    if (!onLine(row)) return;
    if (folding && markerOnScreen(row)) float(row); else fold(row, false);
  }

  function setAll(folded) {
    if (floating) close(false);
    folding = folded;
    hidden = new Set();
    rows().forEach(function (row) {
      row.hidden = folded;
      if (folded) hidden.add(row.id);
    });
    markers();
  }

  function placed() {
    if (!root()) return;
    rows().forEach(function (row) {
      if (hidden.has(row.id) && !(floating && floating.row === row)) row.hidden = true;
    });
    if (!floating) return markers();
    if (floating.row.isConnected) {
      markers();
      if (!floating.box.matches(':popover-open')) floating.box.showPopover();
      return floating.position();
    }
    var was = floating, row = el(was.row.id);
    floating = null;
    was.stop();
    if (!row) return markers();
    fold(row, true);
    if (row.dataset.thread === 'resolved' && !was.resolved) {
      document.dispatchEvent(new CustomEvent('toast', { detail: { type: 'success', message: 'Conversation resolved' } }));
      return refocus(row);
    }
    setTimeout(function () {
      if (floating || !row.isConnected) return;
      float(row);
      floating.box.focus({ preventScroll: true });
    });
  }

  function followHash() {
    var row = /^#thread-\d+$/.test(location.hash) && root() && el(location.hash.slice(1));
    if (row && row.matches('tr[data-thread]')) show(row);
  }

  document.addEventListener('pointerdown', function (e) {
    var marker = e.target.closest('[data-thread-marker]');
    pressed = marker && floating && marker.dataset.threadMarker === floating.row.id ? marker : null;
  }, true);
  document.addEventListener('click', function (e) {
    if (e.target.closest('[data-float-close]')) return close(false);
    if (e.target.closest('[data-unfloat]')) return close(true);
    var marker = e.target.closest('[data-thread-marker]');
    if (!marker) return;
    var row = el(marker.dataset.threadMarker), again = pressed === marker;
    pressed = null;
    if (floating && floating.row === row) return close(false);
    if (again) return;
    if (row.hidden) float(row); else fold(row, true);
  });
  document.addEventListener('threads:placed', placed);
  addEventListener('hashchange', followHash);

  function start() {
    if (floating) floating.stop();
    floating = null;
    if (!root()) return;
    setAll('folding' in root().dataset);
    delete root().dataset.folding;
    followHash();
  }

  window.czThreadFold = { start: start, setAll: setAll };
  start();
})();
