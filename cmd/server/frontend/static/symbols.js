(function () {
  if (window.czSymbols) return;
  window.czSymbols = true;
  // The box opens this long after a click, so that a double-click that selects a word never flashes it.
  var HOLD = 200, AGAIN = 700;
  var NAME = /[\p{L}_$][\p{L}\p{N}_$]*/gu;
  // Keywords, comments, strings, numbers and literals, as the highlighter marks them.
  var NOT_NAMES = /\bhl-(k|c|s|m|l)/;
  var current = null;

  function box() { return document.getElementById('symbol-box'); }
  function rows() { return Array.from(box().querySelectorAll('[data-row]')); }
  // A code cell inside another cell is a suggestion or a quote in a comment.
  function cellOf(el) {
    var cell = el && el.closest && el.closest('[data-symbols] :is(td.whitespace-pre, td.diff-text)');
    return cell && !cell.parentElement.closest('td') ? cell : null;
  }

  function placeOf(cell) {
    var file = cell.closest('[data-symbols]').dataset;
    if (!file.symbols) return placeInDiff(cell, file);
    var row = cell.parentElement, numbered = row.id ? row : row.querySelector('[id^="L"]');
    return numbered && {
      url: file.symbols, skip: 0,
      params: { path: file.symbolsPath, line: numbered.id.slice(1), ref: file.symbolsRef, view: file.symbolsView }
    };
  }

  // A diff row is [number, code] in a one-sided file, [old, new, code] or [old, new, sign, code] when unified, and
  // [old, code, new, code] when split.
  function lineIn(row, old) {
    var cells = row.cells, split = cells.length === 4 && !cells[3].matches('.diff-text');
    var cell = cells[old || cells.length === 2 ? 0 : split ? 2 : 1];
    var number = /(\d+)\s*$/.exec(cell.textContent);
    return number ? number[1] : '';
  }
  function signOf(cell) { return cell.matches('.diff-code') ? cell.textContent[0] : cell.previousElementSibling.textContent.trim() || ' '; }

  // An unchanged line is looked up on the new side, also in the split view's left column.
  function placeInDiff(cell, file) {
    var old = signOf(cell) === '-', url = old ? file.symbolsOld : file.symbolsNew;
    if (!url) return null;
    var params = { path: old ? file.symbolsOldPath : file.symbolsNewPath, line: lineIn(cell.parentElement, old), view: 'diff' };
    if (old) params.old = '1';
    if (file.symbolsPull) params.pull = file.symbolsPull;
    return params.line && { url: url, skip: cell.matches('.diff-code') ? 1 : 0, params: params };
  }

  // The rows of this page's diff that show lines of one file at the commit that url reads.
  function shownLines(url, path) {
    var lines = {}, root = document.getElementById('diff-root'), hidden = root && (root.dataset.view === 'split' ? '.diff-unified' : '.diff-split');
    document.querySelectorAll('[data-symbols=""]').forEach(function (file) {
      ['Old', 'New'].forEach(function (side) {
        if (file.dataset['symbols' + side] !== url || file.dataset['symbols' + side + 'Path'] !== path) return;
        file.querySelectorAll('tr').forEach(function (row) {
          if (row.cells.length < 2 || row.parentElement.closest('td') || (hidden && row.closest(hidden)) || row.matches('.hide-ws .ws-only')) return;
          var line = lineIn(row, side === 'Old');
          if (line && !lines[line]) lines[line] = row;
        });
      });
    });
    return lines;
  }

  function markShown(q) {
    var files = {};
    rows().forEach(function (row) {
      var path = row.dataset.path;
      if (!path) return;
      var shown = (files[path] = files[path] || shownLines(q.url, path))[row.dataset.line];
      if (!shown) return;
      targets.set(row, shown);
      row.removeAttribute('target');
      row.querySelector('[data-symbol-here]').hidden = false;
      row.querySelector('[data-symbol-away]').remove();
    });
  }
  var targets = new WeakMap();

  function goTo(line) {
    var file = line.closest('[data-symbols]');
    if (window.czPullFiles && file.matches('.diff-file[data-path]')) czPullFiles.reveal(file);
    else if (file.tagName === 'DETAILS') file.open = true;
    line.tabIndex = -1;
    line.focus({ preventScroll: true });
    line.scrollIntoView({ block: 'center' });
    line.removeAttribute('data-symbol-target');
    void line.offsetWidth;
    line.setAttribute('data-symbol-target', '');
  }

  function wordAt(x, y) {
    var node, offset, at;
    if (document.caretPositionFromPoint) {
      if ((at = document.caretPositionFromPoint(x, y))) { node = at.offsetNode; offset = at.offset; }
    } else if (document.caretRangeFromPoint) {
      if ((at = document.caretRangeFromPoint(x, y))) { node = at.startContainer; offset = at.startOffset; }
    }
    if (!node || node.nodeType !== 3) return null;
    var cell = cellOf(node.parentElement), mark = node.parentElement.closest('[class*="hl-"]');
    if (!cell || (mark && NOT_NAMES.test(mark.className))) return null;
    var m;
    NAME.lastIndex = 0;
    while ((m = NAME.exec(node.data))) {
      if (offset < m.index || offset > m.index + m[0].length) continue;
      var range = document.createRange();
      range.setStart(node, m.index);
      range.setEnd(node, m.index + m[0].length);
      var r = range.getBoundingClientRect();
      // The caret nearest to an empty part of the line is one at a word's end.
      return x < r.left - 1 || x > r.right + 1 ? null : { name: m[0], range: range, cell: cell };
    }
    return null;
  }

  function columnOf(word) {
    var before = document.createRange();
    before.selectNodeContents(word.cell);
    before.setEnd(word.range.startContainer, word.range.startOffset);
    return before.toString().length;
  }

  var pointed = null, moved = 0;
  function underline(word) {
    if (pointed && (!word || pointed !== word.cell)) pointed.style.cursor = '';
    pointed = word && word.cell;
    if (pointed) pointed.style.cursor = 'pointer';
    if (!window.Highlight) return;
    if (word) CSS.highlights.set('cz-symbol', new Highlight(word.range)); else CSS.highlights.delete('cz-symbol');
  }
  document.addEventListener('pointermove', function (e) {
    if (e.pointerType !== 'mouse') return;
    cancelAnimationFrame(moved);
    moved = requestAnimationFrame(function () {
      underline(!e.buttons && cellOf(e.target) ? wordAt(e.clientX, e.clientY) : null);
    });
  });

  function rectOf(range) {
    var last = range.getBoundingClientRect();
    return function () {
      if (range.startContainer.isConnected) last = range.getBoundingClientRect();
      return last;
    };
  }

  function ask(q) {
    cancel();
    current = q;
    q.hold = setTimeout(function () { q.held = true; show(q); }, HOLD);
    request(q);
  }

  function cancel() {
    if (!current) return;
    clearTimeout(current.hold);
    clearTimeout(current.again);
    if (current.abort) current.abort.abort();
    current = null;
  }

  function request(q, again) {
    q.abort = new AbortController();
    var params = new URLSearchParams(q.params);
    if (again) params.set('again', '1');
    fetch(q.url + '?' + params, { signal: q.abort.signal }).then(function (res) {
      if (res.status === 204) return { template: 'symbol-no-name' };
      if (res.ok) return res.text().then(function (html) { return { html: html }; });
      if (res.status === 429) return { error: 'That was a lot of lookups. Wait a minute first.' };
      if (res.status === 404) return { error: 'This commit isn’t available any more.' };
      return { error: 'That didn’t work (HTTP ' + res.status + ').' };
    }).catch(function () { return { error: 'That didn’t reach the server.' }; }).then(function (answer) {
      if (current !== q) return;
      q.answer = answer;
      show(q);
    });
  }

  function show(q) {
    var answer = q.answer, b = box();
    if (!b) return;
    if (q.jump && answer && answer.html) {
      var parsed = document.createElement('template');
      parsed.innerHTML = answer.html;
      if (!parsed.content.querySelector('[data-symbol-again]')) {
        var first = parsed.content.querySelector('[data-definition]');
        q.jump = false;
        var line = first && first.dataset.path && shownLines(q.url, first.dataset.path)[first.dataset.line];
        if (line) targets.set(first, line);
        if (first && follow(first, true)) {
          if (q.open) czPopdown.close(b); else cancel();
          return;
        }
      }
    }
    if (!q.held) return;
    if (answer && answer.template && !q.open) { cancel(); return; }

    var focused = b.contains(document.activeElement) && document.activeElement !== b ? document.activeElement.getAttribute('href') || '' : null;
    var opening = !q.open, scrolled = opening ? 0 : b.scrollTop;
    if (answer && answer.html) {
      b.innerHTML = answer.html;
      markShown(q);
    } else {
      b.replaceChildren(document.getElementById(answer ? answer.template || 'symbol-error' : 'symbol-loading').content.cloneNode(true));
      b.querySelector('[data-symbol-name]').textContent = q.name;
      if (answer && answer.error) b.querySelector('[data-symbol-message]').textContent = answer.error;
    }
    if (opening) {
      q.open = true;
      czPopdown.open(b, q.rect, q.back);
    } else czPopdown.place();
    b.scrollTop = scrolled;
    var all = rows(), at = focused && all.find(function (row) { return row.getAttribute('href') === focused; });
    if (at || opening || !b.contains(document.activeElement) || document.activeElement === b) (at || all[0] || b).focus({ preventScroll: true });
    if (b.querySelector('[data-symbol-again]')) q.again = setTimeout(function () { request(q, true); }, AGAIN);
  }

  // Returns false when the browser blocked the new tab, so that the box can offer the link instead.
  function follow(row, byScript) {
    var line = targets.get(row);
    if (line && line.isConnected) {
      goTo(line);
      return true;
    }
    if (row.target === '_blank') {
      if (!byScript) return true;
      var tab = window.open(row.href);
      if (tab) tab.opener = null;
      return !!tab;
    }
    if (byScript) location.assign(row.href);
    return true;
  }

  document.addEventListener('click', function (e) {
    var b = box();
    if (!b) return;
    if (b.contains(e.target)) {
      if (e.target.closest('[data-symbol-retry]') && current) {
        current.answer = null;
        show(current);
        request(current);
        return;
      }
      var row = e.target.closest('[data-row]');
      if (!row || e.metaKey || e.ctrlKey || e.shiftKey) return;
      if (targets.get(row)) e.preventDefault();
      czPopdown.close(b);
      follow(row);
      return;
    }
    if (e.button || e.detail > 1 || e.shiftKey || e.altKey || !cellOf(e.target) || !getSelection().isCollapsed) return;
    var word = wordAt(e.clientX, e.clientY), place = word && placeOf(word.cell);
    if (!place) return;
    place.params.col = columnOf(word) - place.skip;
    ask({ url: place.url, params: place.params, name: word.name, rect: rectOf(word.range), back: document.activeElement, jump: e.metaKey || e.ctrlKey });
  });
  document.addEventListener('pointerdown', function () { if (current && !current.open) cancel(); });
  document.addEventListener('popdown:close', function (e) { if (e.target === box() && current && current.open) cancel(); });

  document.addEventListener('keydown', function (e) {
    var b = box();
    if (!b) return;
    if (e.key === 'Escape' && current && !current.open) { cancel(); return; }
    if (!b.contains(e.target) || !/^(ArrowDown|ArrowUp|Home|End)$/.test(e.key)) return;
    var all = rows(), i = all.indexOf(document.activeElement);
    if (!all.length || /^(INPUT|TEXTAREA)$/.test(e.target.tagName)) return;
    e.preventDefault();
    i = { ArrowDown: i + 1, ArrowUp: i - 1, Home: 0, End: all.length - 1 }[e.key];
    all[Math.max(0, Math.min(all.length - 1, i))].focus();
  });
})();
