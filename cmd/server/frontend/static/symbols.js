(function () {
  if (window.czSymbols) return;
  window.czSymbols = true;
  var HOLD = 200, AGAIN = 700, SUGGESTIONS = 12;
  var NAME = /[\p{L}_$][\p{L}\p{N}_$]*/gu, TYPED = /^(@{0,2}|#)[\p{L}_$][\p{L}\p{N}_$]*[?!]?$/u;
  var SIGNED = [
    [/\.rb$/i, /@{0,2}[\p{L}_][\p{L}\p{N}_]*(?:[?!](?!=))?/gu],
    [/\.[cm]?[jt]sx?$/i, /#?[\p{L}_$][\p{L}\p{N}_$]*/gu]
  ];
  var NOT_NAMES = /\bhl-(k|c(?!p\b)|s(?!s\b)|m|l)/;
  var current = null;

  function box() { return document.getElementById('symbol-box'); }
  function rows() { return Array.from(box().querySelectorAll('[data-row]')); }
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

  function numberIn(cell) {
    var badge = cell.querySelector('[data-thread-marker]');
    if (badge) {
      cell = cell.cloneNode(true);
      cell.querySelectorAll('[data-thread-marker]').forEach(function (b) { b.remove(); });
    }
    var number = /(\d+)\s*$/.exec(cell.textContent);
    return number ? number[1] : '';
  }
  function lineIn(row, old) {
    var cells = row.cells, split = cells.length === 4 && !cells[3].matches('.diff-text');
    return numberIn(cells[old || cells.length === 2 ? 0 : split ? 2 : 1]);
  }
  function signOf(cell) { return cell.matches('.diff-code') ? cell.textContent[0] : cell.previousElementSibling.textContent.trim() || ' '; }

  function sideOf(file, old) {
    var url = old ? file.symbolsOld : file.symbolsNew;
    if (!url) return null;
    var params = { path: old ? file.symbolsOldPath : file.symbolsNewPath, view: 'diff' };
    if (old) params.old = '1';
    if (file.symbolsPull) params.pull = file.symbolsPull;
    return { url: url, params: params };
  }

  function placeInDiff(cell, file) {
    var old = signOf(cell) === '-', place = sideOf(file, old), line = place && lineIn(cell.parentElement, old);
    if (!line) return null;
    place.params.line = line;
    place.skip = cell.matches('.diff-code') ? 1 : 0;
    return place;
  }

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
      targets.set(row, { line: shown, url: q.url });
      row.removeAttribute('target');
      row.querySelector('[data-symbol-here]').hidden = false;
      row.querySelector('[data-symbol-away]').remove();
    });
  }
  var targets = new WeakMap();

  var ARRIVAL = 'cz:symbol-arrival', ARRIVES_WITHIN = 60000;

  function bare(name) { return name.replace(/^[@#$]+|[?!]$/g, ''); }

  function markName(row, name, url) {
    if (!window.Highlight) return;
    CSS.highlights.delete('cz-symbol-target');
    if (!row || !name) return;
    var ranges = [];
    Array.from(row.cells).forEach(function (cell) {
      if (cellOf(cell) !== cell) return;
      var place = url && placeOf(cell);
      if (url && (!place || place.url !== url)) return;
      var walk = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT);
      while (walk.nextNode()) {
        namesIn(walk.currentNode, cell).forEach(function (m) {
          if (bare(m[0]) !== bare(name)) return;
          var range = document.createRange();
          range.setStart(walk.currentNode, m.index);
          range.setEnd(walk.currentNode, m.index + m[0].length);
          ranges.push(range);
        });
      }
    });
    if (ranges.length) CSS.highlights.set('cz-symbol-target', new Highlight(...ranges));
  }

  function leaveFor(row, name) {
    var to = new URL(row.getAttribute('href'), location.href);
    try { localStorage.setItem(ARRIVAL, JSON.stringify({ at: to.pathname + to.hash, name: name, when: Date.now() })); } catch (e) {}
    if (to.pathname === location.pathname && to.hash === location.hash) setTimeout(arrive);
  }

  function arrive() {
    var arrival = null;
    try { arrival = JSON.parse(localStorage.getItem(ARRIVAL)); } catch (e) {}
    if (!arrival || arrival.at !== location.pathname + location.hash || Date.now() - arrival.when > ARRIVES_WITHIN) { markName(null); return; }
    try { localStorage.removeItem(ARRIVAL); } catch (e) {}
    var line = document.getElementById(location.hash.slice(1));
    markName(line && line.closest('tr'), arrival.name);
  }
  arrive();
  addEventListener('hashchange', arrive);

  function goTo(line, name, url) {
    var file = line.closest('[data-symbols]');
    if (window.czPullFiles && file.matches('.diff-file[data-path]')) czPullFiles.reveal(file);
    else if (file.tagName === 'DETAILS') file.open = true;
    line.tabIndex = -1;
    line.focus({ preventScroll: true });
    line.scrollIntoView({ block: 'center' });
    document.querySelectorAll('[data-symbol-target]').forEach(function (row) { row.removeAttribute('data-symbol-target'); });
    line.setAttribute('data-symbol-target', '');
    markName(line, name, url);
  }

  function namesIn(node, cell) {
    var mark = node.parentElement.closest('[class*="hl-"]');
    if (mark && NOT_NAMES.test(mark.className)) return [];
    var file = cell.closest('[data-symbols]').dataset, path = file.symbolsPath || file.symbolsNewPath || file.symbolsOldPath || '';
    var signed = SIGNED.find(function (s) { return s[0].test(path); });
    return Array.from(node.data.matchAll(signed ? signed[1] : NAME)).filter(function (m) {
      return !mark || !/\bhl-cp\b/.test(mark.className) || !/#\s*$/.test(node.data.slice(0, m.index));
    });
  }

  function wordAt(x, y) {
    var node, offset, at;
    if (document.caretPositionFromPoint) {
      if ((at = document.caretPositionFromPoint(x, y))) { node = at.offsetNode; offset = at.offset; }
    } else if (document.caretRangeFromPoint) {
      if ((at = document.caretRangeFromPoint(x, y))) { node = at.startContainer; offset = at.startOffset; }
    }
    if (!node || node.nodeType !== 3) return null;
    var cell = cellOf(node.parentElement);
    if (!cell) return null;
    for (var m of namesIn(node, cell)) {
      if (offset < m.index || offset > m.index + m[0].length) continue;
      var range = document.createRange();
      range.setStart(node, m.index);
      range.setEnd(node, m.index + m[0].length);
      var r = range.getBoundingClientRect();
      return x < r.left - 1 || x > r.right + 1 ? null : { name: m[0], range: range, cell: cell };
    }
    return null;
  }

  function columnOf(cell, node, offset) {
    if (/[$@#]/.test(node.data[offset])) offset++;
    var before = document.createRange();
    before.selectNodeContents(cell);
    before.setEnd(node, offset);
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
        if (line) targets.set(first, { line: line, url: q.url });
        if (first && follow(first, nameIn(parsed.content), true)) {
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

  function namesOnScreen() {
    var names = new Map();
    document.querySelectorAll('[data-symbols] :is(td.whitespace-pre, td.diff-text)').forEach(function (cell) {
      if (!cell.offsetParent || cellOf(cell) !== cell) return;
      var place, walk = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT);
      while (walk.nextNode()) {
        var node = walk.currentNode;
        namesIn(node, cell).forEach(function (m) {
          var name = m[0], known = names.get(name);
          if (name.length < 2 || (known && !known.params.old)) return;
          if (place === undefined) place = placeOf(cell);
          if (place && (!known || !place.params.old)) names.set(name, { url: place.url, skip: place.skip, params: place.params, cell: cell, node: node, offset: m.index });
        });
      }
    });
    return names;
  }

  function anyPlace(names) {
    var first = Array.from(names.values()).find(function (place) { return !place.params.old; });
    var file = document.querySelector('[data-symbols-new]') || document.querySelector('[data-symbols]');
    if (first || !file) return first;
    var d = file.dataset;
    return d.symbols ? { url: d.symbols, params: { path: d.symbolsPath, ref: d.symbolsRef, view: d.symbolsView } } : sideOf(d, !d.symbolsNew);
  }

  function rectOfButton(button) {
    return function () {
      var r = button.getBoundingClientRect(), top = Math.max(0, Math.min(r.top, innerHeight - r.height));
      return { left: r.left, right: r.right, top: top, bottom: top + r.height };
    };
  }

  function find(button) {
    var b = box(), names = namesOnScreen(), elsewhere = anyPlace(names);
    if (!b || !elsewhere) return;
    cancel();
    var all = Array.from(names.keys()).sort(function (x, y) { return x.localeCompare(y); }), shown = [], at = 0;
    b.replaceChildren(document.getElementById('symbol-find').content.cloneNode(true));
    b.querySelector(elsewhere.params.view === 'diff' ? '[data-symbol-in-file]' : '[data-symbol-in-diff]').remove();
    var field = b.querySelector('input'), list = b.querySelector('ul'), heading = b.querySelector('[data-symbol-found]'), status = b.querySelector('[role=status]');
    var rect = rectOfButton(button), focused = document.activeElement;
    var back = focused && focused !== document.body && !b.contains(focused) ? focused : button;

    function select(i) {
      at = i;
      Array.from(list.children).forEach(function (li, n) { li.setAttribute('aria-selected', n === at); });
      if (shown.length) field.setAttribute('aria-activedescendant', 'symbol-name-' + at); else field.removeAttribute('aria-activedescendant');
    }
    function paint() {
      var typed = field.value.trim(), q = typed.toLowerCase(), isName = TYPED.test(typed);
      var starts = [], holds = [];
      all.forEach(function (name) {
        var i = name.toLowerCase().indexOf(q);
        if (i >= 0) (i ? holds : starts).push(name);
      });
      shown = starts.concat(holds).slice(0, SUGGESTIONS);
      heading.hidden = !shown.length;
      if (isName && !names.has(typed)) shown.push(typed);
      list.replaceChildren.apply(list, shown.map(function (name, i) {
        var li = document.getElementById('symbol-option').content.cloneNode(true).firstElementChild;
        li.id = 'symbol-name-' + i;
        li.querySelector('[data-symbol-name]').textContent = name;
        li.querySelector('[data-symbol-anywhere]').hidden = names.has(name);
        return li;
      }));
      field.setAttribute('aria-expanded', !!shown.length);
      status.textContent = shown.length ? '' : typed ? 'That isn’t a name.' : 'Type a name to look for it.';
      select(names.has(typed) ? shown.indexOf(typed) : 0);
      if (b.open) czPopdown.place();
    }
    function choose(name) {
      if (!name) return;
      var known = names.get(name), place = known || elsewhere, params = Object.assign({}, place.params, { name: name });
      if (known && known.node.isConnected) params.col = columnOf(known.cell, known.node, known.offset) - known.skip; else delete params.line;
      current = { url: place.url, params: params, name: name, rect: rect, back: back, held: true, open: true };
      show(current);
      request(current);
    }
    field.addEventListener('input', paint);
    field.addEventListener('keydown', function (e) {
      if (e.isComposing) return;
      if (e.key === 'Enter') { e.preventDefault(); choose(shown[at]); return; }
      var step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
      if (!step || !shown.length) return;
      e.preventDefault();
      select((at + step + shown.length) % shown.length);
      list.children[at].scrollIntoView({ block: 'nearest' });
    });
    list.addEventListener('click', function (e) {
      var li = e.target.closest('[role=option]');
      if (li) choose(shown[Array.prototype.indexOf.call(list.children, li)]);
    });
    paint();
    czPopdown.open(b, rect, back);
    field.focus({ preventScroll: true });
  }

  function nameIn(root) { return root.querySelector('[data-symbol-name]').textContent; }

  function follow(row, name, byScript) {
    var target = targets.get(row);
    if (target && target.line.isConnected) {
      goTo(target.line, name, target.url);
      return true;
    }
    leaveFor(row, name);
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
    var button = e.target.closest('[data-symbol-find]');
    if (button) { find(button); return; }
    if (b.contains(e.target)) {
      if (e.target.closest('[data-symbol-retry]') && current) {
        current.answer = null;
        show(current);
        request(current);
        return;
      }
      var row = e.target.closest('[data-row]');
      if (!row) return;
      if (e.metaKey || e.ctrlKey || e.shiftKey) { leaveFor(row, nameIn(b)); return; }
      if (targets.get(row)) e.preventDefault();
      czPopdown.close(b);
      follow(row, nameIn(b));
      return;
    }
    if (e.button || e.detail > 1 || e.shiftKey || e.altKey || !cellOf(e.target) || !getSelection().isCollapsed) return;
    var word = wordAt(e.clientX, e.clientY), place = word && placeOf(word.cell);
    if (!place) return;
    place.params.col = columnOf(word.cell, word.range.startContainer, word.range.startOffset) - place.skip;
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
