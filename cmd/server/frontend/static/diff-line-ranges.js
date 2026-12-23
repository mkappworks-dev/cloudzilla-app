// Comments on several lines: drag from a line's gutter, or click one line and Shift-click another. A plain click stays
// with the button's own hx-get. Both ends must be commentable lines on the same side of one hunk, so a range never covers
// lines the diff doesn't show.
(function () {
  if (window.czDiffLineRanges) return;
  window.czDiffLineRanges = true;
  var last = null;
  var drag = null;
  var range = null;
  // Matches maxCommentLines on the server.
  var MAX_LINES = 500;

  function buttonIn(target) {
    var cell = target.closest('#diff-root td');
    if (!cell) return null;
    var own = cell.querySelector(':scope > .line-comment-button');
    // The unified table's second number column has no button of its own.
    return own || (!cell.closest('.diff-split') && cell.classList.contains('select-none')
      && cell.parentElement.querySelector(':scope > td > .line-comment-button')) || null;
  }
  function side(button) { return button.dataset.commentLine.split('-')[0]; }
  function line(button) { return +button.dataset.commentLine.split('-')[1]; }
  function onSide(row, s) { return row.querySelector(':scope > td > .line-comment-button[data-comment-line^="' + s + '-"]'); }

  // The rows from one button to a row further up or down, cut short at the edge of the hunk.
  function span(from, toRow) {
    var start = from.closest('tr');
    if (start.parentElement !== toRow.parentElement) return null;
    var down = start.compareDocumentPosition(toRow) & Node.DOCUMENT_POSITION_FOLLOWING;
    var rows = [start], end = from;
    for (var row = start; row !== toRow && rows.length < MAX_LINES;) {
      row = down ? row.nextElementSibling : row.previousElementSibling;
      if (!row) break;
      if (row.dataset.line) continue;
      if (!row.dataset.lines) break;
      rows.push(row);
      end = onSide(row, side(from)) || end;
    }
    while (rows[rows.length - 1] !== end.closest('tr')) rows.pop();
    return { from: from, end: end, rows: rows };
  }

  function picking(on) {
    var root = document.getElementById('diff-root');
    if (root) root.classList.toggle('picking-lines', on);
  }

  function mark(rows) {
    document.querySelectorAll('#diff-root tr.line-picked').forEach(function (tr) { tr.classList.remove('line-picked'); });
    rows.forEach(function (tr) { tr.classList.add('line-picked'); });
  }

  function open(picked) {
    var first = line(picked.from) < line(picked.end) ? picked.from : picked.end;
    var bottom = first === picked.from ? picked.end : picked.from;
    [picked.from, picked.end].forEach(function (b) {
      var form = b !== bottom && document.querySelector(b.getAttribute('hx-target') + ' form');
      if (form && !form.elements.body.value.trim()) form.remove();
    });
    var url = new URL(bottom.getAttribute('hx-get'), location.href);
    url.searchParams.set('start_line', line(first));
    var target = bottom.getAttribute('hx-target');
    range = { rows: picked.rows, target: target, ready: false };
    mark(picked.rows);
    last = picked.from;
    htmx.ajax('GET', url.pathname + url.search, { target: target, swap: 'innerHTML' });
  }

  function clearIfClosed() {
    if (!range) return;
    var form = document.querySelector(range.target + ' input[name=start_line]');
    if (form) range.ready = true;
    else if (range.ready) { range = null; mark([]); }
  }

  document.addEventListener('pointerdown', function (e) {
    var from = e.button === 0 && !e.shiftKey && buttonIn(e.target);
    if (from) drag = { from: from, picked: null, id: e.pointerId };
  });
  document.addEventListener('pointermove', function (e) {
    if (!drag || e.pointerId !== drag.id) return;
    var under = document.elementFromPoint(e.clientX, e.clientY);
    var row = under && under.closest('tr[data-lines]');
    if (!row || (!drag.picked && row === drag.from.closest('tr'))) return;
    var picked = span(drag.from, row);
    if (!picked) return;
    drag.picked = picked;
    picking(true);
    mark(picked.rows);
  });
  function stop(e) {
    if (!drag || e.pointerId !== drag.id) return;
    var picked = drag.picked;
    drag = null;
    picking(false);
    if (!picked) return;
    if (e.type === 'pointerup' && picked.end !== picked.from) open(picked);
    else mark(range ? range.rows : []);
  }
  document.addEventListener('pointerup', stop);
  document.addEventListener('pointercancel', stop);

  // Captured, so the button's own hx-get doesn't also open a form for the one line.
  document.addEventListener('click', function (e) {
    var button = e.target.closest('#diff-root .line-comment-button');
    if (!button) return;
    if (e.shiftKey && last && last !== button && last.isConnected && side(last) === side(button)) {
      var picked = span(last, button.closest('tr'));
      if (picked && picked.end === button) {
        e.preventDefault();
        e.stopImmediatePropagation();
        open(picked);
        return;
      }
    }
    last = button;
  }, true);
  document.addEventListener('click', function () { setTimeout(clearIfClosed); });
  document.addEventListener('htmx:after:swap', clearIfClosed);
})();
