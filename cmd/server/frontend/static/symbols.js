(function () {
  if (window.czSymbols) return;
  window.czSymbols = true;
  var HOLD = 200, AGAIN = 700, SUGGESTIONS = 12, SUGGESTIONS_WITH_MORE = 5, TYPING = 150, SEARCH_AGAIN = 1000;
  var NAME = /[\p{L}_$][\p{L}\p{N}_$]*/gu, TYPED = /^(@{0,2}|#)[\p{L}_$][\p{L}\p{N}_$]*[?!]?$/u, PART = /^[\p{L}\p{M}\p{N}_$@#?!]{2,200}$/u;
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
      var first = parsed.content.querySelector('[data-definition]');
      if (q.surely && first || !parsed.content.querySelector('[data-symbol-again]')) {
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

  // The same rules as internal/symbols/search.go.
  var JOINS = /[_$@#]/, UPPER = /\p{Lu}/u, LOWER = /\p{Ll}/u, DIGIT = /\p{Nd}/u;
  function fold(text) { return text.replace(/\p{Lu}/gu, function (c) { var low = c.toLowerCase(); return low.length === c.length ? low : c; }); }
  function startsWord(name, i) {
    if (!i) return true;
    var c = name[i], before = name[i - 1];
    if (JOINS.test(c)) return false;
    if (JOINS.test(before)) return true;
    if (DIGIT.test(c)) return !DIGIT.test(before);
    return UPPER.test(c) && (!UPPER.test(before) || LOWER.test(name[i + 1] || ''));
  }
  function matchWords(name, folded, letters) {
    if (!letters) return null;
    var next = 0, steps = [{}], start, end, from, k;
    for (k = 0; k < folded.length; k++) if (folded[k] === letters[next]) next++;
    if (next < letters.length) return null;
    for (start = 0; start < name.length; start = end) {
      for (end = start + 1; end < name.length && !startsWord(name, end);) end++;
      for (from = steps.length - 1; from >= 0; from--) {
        if (!steps[from]) continue;
        for (k = 0; start + k < end && from + k < letters.length && folded[start + k] === letters[from + k]; k++) {
          steps[from + k + 1] = steps[from + k + 1] || { from: from, at: start };
        }
      }
      if (steps[letters.length]) {
        var parts = [];
        for (var to = letters.length; to; to = steps[to].from) parts.unshift([steps[to].at, steps[to].at + to - steps[to].from]);
        return parts;
      }
    }
    return null;
  }
  function match(name, typed) {
    if (!typed) return { rank: 0, parts: [] };
    var folded = fold(name), text = fold(typed), first = folded.indexOf(text);
    if (first < 0) {
      var words = typed.length > 1 && matchWords(name, folded, text.replace(/[_$@#]/g, ''));
      return words && { rank: 4, parts: words };
    }
    for (var at = first; at > 0 && !startsWord(name, at);) at = folded.indexOf(text, at + 1);
    return { rank: folded === text ? 0 : !first ? 1 : at > 0 ? 2 : 3, parts: [[at > 0 ? at : first, (at > 0 ? at : first) + text.length]] };
  }

  function part(id) { return document.getElementById(id).content.cloneNode(true).firstElementChild; }
  function writeName(option, name, parts) {
    var at = 0, slot = option.querySelector('[data-symbol-name]');
    slot.textContent = '';
    parts.forEach(function (p) {
      var mark = part('symbol-mark');
      mark.textContent = name.slice(p[0], p[1]);
      slot.append(name.slice(at, p[0]), mark);
      at = p[1];
    });
    slot.append(name.slice(at));
  }

  var stopSearch = function () {};

  // Calls back with each answer to the last text only.
  function searcher(place, answered) {
    var timer = 0, abort = null, last = null;
    function stop() {
      clearTimeout(timer);
      if (abort) abort.abort();
      abort = null;
    }
    function ask(text, again) {
      var own = abort = new AbortController(), params = new URLSearchParams({ q: text, path: place.params.path });
      if (place.params.pull) params.set('pull', place.params.pull);
      if (again) params.set('again', '1');
      fetch(place.url + '/search?' + params, { signal: own.signal }).then(function (res) {
        if (res.ok) return res.text().then(function (html) { return { html: html }; });
        if (res.status === 429) return { error: 'That was a lot of searches. Wait a minute first.' };
        if (res.status === 404) return { error: 'This commit isn’t available any more.' };
        return { error: 'The rest of the repository couldn’t be searched.', retry: true };
      }).catch(function () { return { error: 'The rest of the repository couldn’t be searched.', retry: true }; }).then(function (res) {
        if (abort !== own) return;
        var parsed = document.createElement('template'), answer = { text: text, options: [], note: null };
        if (res.error) {
          if (last && last.text === text) answer = Object.assign({}, last);
          answer.failed = true;
          answer.note = part('symbol-find-note');
          answer.note.querySelector('[data-symbol-message]').textContent = res.error;
          if (!res.retry) answer.note.querySelector('[data-symbol-retry]').remove();
        } else {
          parsed.innerHTML = res.html;
          var found = parsed.content.querySelector('[data-symbol-found]');
          answer.note = parsed.content.querySelector('[role=status]');
          if (found) {
            answer.options = Array.from(found.children);
            answer.more = found.hasAttribute('data-symbol-more');
            answer.folder = found.hasAttribute('data-symbol-folder');
          }
        }
        if (parsed.content.querySelector('[data-symbol-again]')) timer = setTimeout(function () { ask(text, true); }, SEARCH_AGAIN);
        last = answer;
        answered(answer);
      });
    }
    return {
      stop: stop,
      ask: function (text, wait) {
        stop();
        timer = setTimeout(function () { ask(text); }, wait);
      }
    };
  }

  function find(button) {
    var b = box(), names = namesOnScreen(), elsewhere = anyPlace(names);
    if (!b || !elsewhere) return;
    cancel();
    stopSearch();
    var all = Array.from(names.keys()).sort(function (x, y) { return x.localeCompare(y); }), shown = [], at = 0, picked = null, answer = null;
    b.replaceChildren(document.getElementById('symbol-find').content.cloneNode(true));
    var field = b.querySelector('input'), list = b.querySelector('#symbol-names'), notes = b.querySelector('[data-symbol-notes]'), status = b.querySelector('[data-symbol-status]');
    var rect = rectOfButton(button), focused = document.activeElement;
    var back = focused && focused !== document.body && !b.contains(focused) ? focused : button;
    var search = searcher(elsewhere, function (a) { answer = a; paint(); });
    stopSearch = search.stop;

    function select(i) {
      at = i;
      shown.forEach(function (option, n) { option.setAttribute('aria-selected', n === at); });
      if (shown.length) field.setAttribute('aria-activedescendant', shown[at].id); else field.removeAttribute('aria-activedescendant');
    }
    function group(title, options) {
      if (!options.length) return;
      var g = part('symbol-group');
      g.setAttribute('aria-label', title || 'Exact name');
      if (title) g.firstElementChild.textContent = title; else { g.firstElementChild.remove(); g.classList.add('pt-1'); }
      options.forEach(function (option) {
        option.id = 'symbol-name-' + shown.length;
        shown.push(option);
        g.append(option);
      });
      list.append(g);
      return g;
    }
    function keyOf(option) { return option.dataset.name + ' ' + (option.dataset.family || ''); }
    function nameOption(name, parts) {
      var option = part('symbol-option');
      option.dataset.name = name;
      writeName(option, name, parts);
      return option;
    }
    function paint() {
      var typed = field.value.trim(), asks = PART.test(typed), current = asks && answer && answer.text === typed;
      var onScreen = [], here = new Set();
      all.forEach(function (name) {
        var m = match(name, typed);
        if (m) onScreen.push({ name: name, m: m });
      });
      onScreen.sort(function (x, y) { return x.m.rank - y.m.rank; });
      onScreen = onScreen.slice(0, asks ? SUGGESTIONS_WITH_MORE : SUGGESTIONS);
      onScreen.forEach(function (o) { here.add(o.name); });
      // Until the answer to this text comes, the last one's names that still match stay.
      var repo = !asks || !answer ? [] : answer.options.filter(function (option) {
        var name = option.dataset.name, m = match(name, typed);
        if (!m && !current || here.has(name) && name !== typed) return false;
        writeName(option, name, m ? m.parts : []);
        return true;
      });

      list.replaceChildren();
      shown = [];
      group(elsewhere.params.view === 'diff' ? 'In the files on screen' : 'In this file', onScreen.map(function (o) { return nameOption(o.name, o.m.parts); }));
      var inRepo = group(answer && answer.folder ? 'In this folder' : 'In this repository', repo);
      if (inRepo && current && answer.more) {
        var more = document.createElement('p');
        more.className = 'px-4 pt-1 text-[12px] text-muted-foreground';
        more.textContent = 'There are more. Type more of the name.';
        inRepo.append(more);
      }
      var found = shown.length, stay = shown.findIndex(function (option) { return picked ? keyOf(option) === picked : option.dataset.name === typed; });
      if (TYPED.test(typed) && !shown.some(function (option) { return option.dataset.name === typed; })) {
        var exact = nameOption(typed, []);
        exact.append(part('symbol-exact'));
        group('', [exact]);
        if (picked === keyOf(exact)) stay = found;
      }
      var note = asks && answer && answer.note;
      if (!note) notes.replaceChildren(); else if (notes.firstElementChild !== note) notes.replaceChildren(note);
      status.textContent = found ? '' : !typed || typed.length < 2 && (TYPED.test(typed) || /[\p{N}]/u.test(typed)) ? 'Type two letters or more of a name.' : !asks ? 'That isn’t a name.'
        : !current ? 'Searching…' : answer.failed || answer.note && answer.note.hasAttribute('data-symbol-again') ? '' : 'No definition ' + (answer.folder ? 'in this folder ' : '') + 'has “' + typed + '” in its name.';
      field.setAttribute('aria-expanded', !!shown.length);
      select(Math.max(0, stay));
      if (b.open) czPopdown.place();
    }
    function choose(option, jump) {
      if (!option) return;
      stopSearch();
      var name = option.dataset.name, path = option.dataset.path, known = path ? null : names.get(name), place = known || elsewhere, params = Object.assign({}, place.params, { name: name });
      if (known && known.node.isConnected) params.col = columnOf(known.cell, known.node, known.offset) - known.skip; else delete params.line;
      if (path) { params.path = path; params.kind = option.dataset.kind; }
      current = { url: place.url, params: params, name: name, rect: rect, back: back, held: true, open: true, jump: jump, surely: !!path };
      show(current);
      request(current);
    }
    field.addEventListener('input', function () {
      var typed = field.value.trim();
      picked = null;
      if (PART.test(typed)) search.ask(typed, TYPING); else search.stop();
      paint();
    });
    field.addEventListener('keydown', function (e) {
      if (e.isComposing) return;
      if (e.key === 'Enter') { e.preventDefault(); choose(shown[at], e.metaKey || e.ctrlKey); return; }
      var step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
      if (!step || !shown.length) return;
      e.preventDefault();
      select((at + step + shown.length) % shown.length);
      picked = keyOf(shown[at]);
      shown[at].scrollIntoView({ block: 'nearest' });
    });
    list.addEventListener('click', function (e) { choose(e.target.closest('[role=option]'), e.metaKey || e.ctrlKey); });
    notes.addEventListener('click', function (e) {
      if (!e.target.closest('[data-symbol-retry]')) return;
      answer = null;
      search.ask(field.value.trim(), 0);
      paint();
      field.focus({ preventScroll: true });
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
  document.addEventListener('popdown:close', function (e) {
    if (e.target !== box()) return;
    stopSearch();
    if (current && current.open) cancel();
  });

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
