// Run page: log search, timestamps toggle, log windows, and opening the step that holds a #L<n> anchor.
(function () {
  var query = '', matchCase = false, matches = [], total = 0, capped = false, current = 0, searchFailed = false;

  // The window route renders the log body for other lines; the page swaps it in and keeps the Steps the reader opened.
  function loadWindow(url, then) {
    var body = document.getElementById('job-log');
    if (!body) return;
    var open = {};
    body.querySelectorAll('details[data-step]').forEach(function (d) { open[d.dataset.step] = d.open; });
    fetch(url, { credentials: 'same-origin', headers: { 'HX-Request': 'true' } })
      .then(function (r) { if (!r.ok) throw new Error(r.status); return r.text(); })
      .then(function (html) {
        var doc = new DOMParser().parseFromString('<body>' + html, 'text/html');
        var next = doc.getElementById('job-log'), tail = doc.getElementById('job-tail');
        if (!next) return;
        next.querySelectorAll('details[data-step]').forEach(function (d) {
          if (d.dataset.step in open) d.open = open[d.dataset.step];
        });
        // Keep the first row in view where it was, so lines added above it do not push the reader away.
        var kept = null, keptTop = 0;
        var rows = document.querySelectorAll('#job-log [id^="L"]');
        for (var i = 0; i < rows.length; i++) {
          var top = rows[i].getBoundingClientRect().top;
          if (top >= 0 && top < window.innerHeight) { kept = rows[i].id; keptTop = top; break; }
        }
        document.getElementById('job-log').replaceWith(next);
        var again = kept && document.getElementById(kept);
        if (again) window.scrollBy(0, again.getBoundingClientRect().top - keptTop);
        var oldTail = document.getElementById('job-tail');
        if (oldTail) oldTail.remove();
        if (tail) {
          tail.removeAttribute('hx-swap-oob');
          document.getElementById('job-log').after(tail);
          if (window.htmx && htmx.process) htmx.process(tail);
        }
        refresh();
        applySelection();
        if (then) then();
      })
      .catch(function () { /* the note stays; the reader can retry or download the log */ });
  }

  document.addEventListener('click', function (e) {
    var b = e.target.closest('[data-window-url]');
    if (!b || b.id === 'job-log') return;
    e.preventDefault();
    loadWindow(b.dataset.windowUrl);
  });

  document.addEventListener('click', function (e) {
    var t = e.target.closest('[data-expand-all], [data-collapse-all]');
    if (!t) return;
    var open = t.hasAttribute('data-expand-all');
    document.querySelectorAll('#job-steps details').forEach(function (d) { d.open = open; });
  });

  document.addEventListener('click', function (e) {
    var t = e.target.closest('[data-jump-failure]');
    if (!t) return;
    var hash = '#L' + t.dataset.failureLine;
    // Setting the same hash fires no hashchange, so a second click would do nothing.
    if (location.hash === hash) openAnchor();
    else location.hash = hash;
  });

  var anchorTried = '';
  var selAnchor = 0;

  // "#L10" or "#L10-L25" as [from, to], from <= to; null for any other hash.
  function parseRange(hash) {
    var m = /^#L(\d+)(?:-L(\d+))?$/.exec(hash);
    if (!m) return null;
    var a = +m[1], b = m[2] ? +m[2] : a;
    return [Math.min(a, b), Math.max(a, b)];
  }

  function rangeHash(a, b) { return '#L' + a + (b > a ? '-L' + b : ''); }

  function applySelection() {
    document.querySelectorAll('[data-sel]').forEach(function (r) { r.removeAttribute('data-sel'); });
    var old = document.querySelector('[data-copy-link]');
    if (old) old.remove();
    var r = parseRange(location.hash);
    if (!r) return;
    for (var n = r[0]; n <= r[1]; n++) {
      var row = document.getElementById('L' + n);
      if (row) row.setAttribute('data-sel', '');
    }
    var first = document.getElementById('L' + r[0]), tpl = document.getElementById('line-copy-template');
    if (!first || !tpl) return;
    var btn = tpl.content.firstElementChild.cloneNode(true);
    btn.querySelector('[data-copy-label]').textContent = r[1] > r[0] ? 'Copy link to lines ' + r[0] + '–' + r[1] : 'Copy link to line ' + r[0];
    first.appendChild(btn);
  }

  document.addEventListener('click', function (e) {
    var ln = e.target.closest('#job-log a[href^="#L"]');
    if (!ln) return;
    e.preventDefault();
    var n = +ln.getAttribute('href').slice(2);
    var from = e.shiftKey && selAnchor ? Math.min(selAnchor, n) : n;
    var to = e.shiftKey && selAnchor ? Math.max(selAnchor, n) : n;
    if (!e.shiftKey || !selAnchor) selAnchor = n;
    history.replaceState(null, '', rangeHash(from, to));
    applySelection();
  });

  document.addEventListener('click', function (e) {
    var b = e.target.closest('[data-copy-link]');
    if (!b) return;
    var label = b.querySelector('[data-copy-label]'), status = document.getElementById('line-copy-status');
    function done() {
      var text = label.textContent;
      label.textContent = 'Link copied';
      if (status) status.textContent = 'Link copied';
      setTimeout(function () { if (label.isConnected) label.textContent = text; if (status) status.textContent = ''; }, 1500);
    }
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(location.href).then(done, function () { /* clipboard refused: the address bar holds the link */ });
      return;
    }
    var ta = document.createElement('textarea');
    ta.value = location.href;
    document.body.appendChild(ta);
    ta.select();
    try { document.execCommand('copy'); done(); } catch (err) { /* the address bar holds the link */ }
    ta.remove();
  });

  function openAnchor() {
    var r = parseRange(location.hash);
    if (!r) return;
    var row = document.getElementById('L' + r[0]);
    if (!row) {
      // A line past the rendered window: ask for the window around it once, then open it.
      var body = document.getElementById('job-log'), key = 'L' + r[0];
      if (body && body.dataset.windowUrl && anchorTried !== key) {
        anchorTried = key;
        loadWindow(body.dataset.windowUrl + '?around=' + r[0], openAnchor);
      }
      return;
    }
    anchorTried = '';
    for (var n = r[0]; n <= r[1]; n++) {
      var d = document.getElementById('L' + n);
      d = d && d.closest('details');
      if (d) d.open = true;
    }
    selAnchor = r[0];
    applySelection();
    row.scrollIntoView({ block: 'center' });
  }

  function clearMarks() {
    document.querySelectorAll('[data-current]').forEach(function (r) { r.removeAttribute('data-current'); });
    document.querySelectorAll('[data-line] mark').forEach(function (m) {
      m.replaceWith(document.createTextNode(m.textContent));
    });
    document.querySelectorAll('[data-line]').forEach(function (td) { td.normalize(); });
  }

  // The classes live on the input so Tailwind, which scans only templates, generates them.
  function markClass(current) {
    var box = document.getElementById('log-search');
    return box ? box.getAttribute(current ? 'data-mark-current-class' : 'data-mark-class') : '';
  }

  // Marks every occurrence of the query in the rows on the page; the server's answer decides the count.
  function markRows() {
    clearMarks();
    if (!query) return;
    var q = matchCase ? query : query.toLowerCase();
    document.querySelectorAll('[data-line]').forEach(function (td) {
      var walker = document.createTreeWalker(td, NodeFilter.SHOW_TEXT), nodes = [], n;
      while ((n = walker.nextNode())) nodes.push(n);
      nodes.forEach(function (node) {
        var t = node.nodeValue, hay = matchCase ? t : t.toLowerCase(), i = hay.indexOf(q);
        if (i < 0) return;
        var frag = document.createDocumentFragment(), last = 0;
        while (i >= 0) {
          frag.appendChild(document.createTextNode(t.slice(last, i)));
          var mark = document.createElement('mark');
          mark.className = markClass(false);
          mark.textContent = t.slice(i, i + q.length);
          frag.appendChild(mark);
          last = i + q.length;
          i = hay.indexOf(q, last);
        }
        frag.appendChild(document.createTextNode(t.slice(last)));
        node.parentNode.replaceChild(frag, node);
      });
    });
    var cur = matches[current], row = cur && document.getElementById('L' + cur.line), first = row && row.querySelector('mark');
    if (first) first.className = markClass(true);
    if (row) row.setAttribute('data-current', '');
  }

  function markFailure() {
    var b = document.querySelector('[data-jump-failure]'), row = b && document.getElementById('L' + b.dataset.failureLine);
    if (row) row.setAttribute('data-failure', '');
  }

  function showCount() {
    var c = document.querySelector('[data-match-count]');
    if (!c) return;
    if (!query) c.textContent = '';
    else if (!matches.length) c.textContent = searchFailed ? 'Search failed' : 'No matches';
    else c.textContent = (current + 1) + ' of ' + total + (capped ? '+' : '');
    var any = matches.length > 0;
    document.querySelectorAll('[data-search-prev], [data-search-next]').forEach(function (b) { b.disabled = !any; });
  }

  function refresh() {
    markRows();
    markFailure();
    showCount();
  }

  // Moves to match i (wrapping), loading the window around it when the line is not on the page.
  function goTo(i) {
    if (!matches.length) return;
    current = (i + matches.length) % matches.length;
    var line = matches[current].line, row = document.getElementById('L' + line);
    function show() {
      refresh();
      var r = document.getElementById('L' + line), d = r && r.closest('details');
      if (d) d.open = true;
      if (r) r.scrollIntoView({ block: 'center' });
    }
    if (row) { show(); return; }
    var body = document.getElementById('job-log');
    if (body && body.dataset.windowUrl) loadWindow(body.dataset.windowUrl + '?around=' + line, show);
  }

  var searchTimer = 0, searchSeq = 0;

  function runSearch() {
    var box = document.getElementById('log-search');
    query = box ? box.value : '';
    var seq = ++searchSeq;
    matches = []; total = 0; capped = false; current = 0; searchFailed = false;
    if (!query) { refresh(); return; }
    var url = box.dataset.url + '?q=' + encodeURIComponent(query) + (matchCase ? '&case=1' : '');
    fetch(url, { credentials: 'same-origin' })
      .then(function (r) { if (!r.ok) throw new Error(r.status); return r.json(); })
      .then(function (res) {
        if (seq !== searchSeq) return;
        matches = res.matches || []; total = res.total; capped = res.capped;
        refresh();
      })
      .catch(function () { if (seq === searchSeq) { searchFailed = true; refresh(); } });
    refresh();
  }

  document.addEventListener('input', function (e) {
    if (e.target.id !== 'log-search') return;
    clearTimeout(searchTimer);
    searchTimer = setTimeout(runSearch, 250);
  });

  document.addEventListener('keydown', function (e) {
    if (e.target.id !== 'log-search') return;
    if (e.key === 'Enter') {
      e.preventDefault();
      // A pending debounce means the box holds text the answer does not cover yet.
      if (searchTimer) { clearTimeout(searchTimer); searchTimer = 0; runSearch(); return; }
      goTo(current + (e.shiftKey ? -1 : 1));
    } else if (e.key === 'Escape' && e.target.value) {
      e.target.value = '';
      runSearch();
    }
  });

  document.addEventListener('click', function (e) {
    if (e.target.closest('[data-search-next]')) goTo(current + 1);
    else if (e.target.closest('[data-search-prev]')) goTo(current - 1);
    else if (e.target.closest('[data-search-case]')) {
      var b = e.target.closest('[data-search-case]');
      matchCase = b.getAttribute('aria-pressed') !== 'true';
      b.setAttribute('aria-pressed', String(matchCase));
      runSearch();
    }
  });

  // The toggle is an attribute on the Job, so rows a window load or the live tail adds follow it with no script.
  document.addEventListener('click', function (e) {
    if (!e.target.closest('[data-ts-toggle]')) return;
    var job = document.getElementById('job');
    if (!job) return;
    var on = job.toggleAttribute('data-ts');
    // Phones get the toggle as a View menu checkbox, wider screens as a button; both must show the state.
    document.querySelectorAll('[data-ts-toggle]').forEach(function (b) {
      b.setAttribute(b.getAttribute('role') === 'menuitemcheckbox' ? 'aria-checked' : 'aria-pressed', String(on));
    });
  });

  // The live tail appends rows under a search that is still active; mark them too.
  var job = document.getElementById('job');
  if (job) {
    var observer = new MutationObserver(function () {
      if (!query) return;
      refresh();
      // refresh's own DOM edits are queued as records; dropping them stops the observer re-triggering itself.
      observer.takeRecords();
    });
    observer.observe(job, { childList: true, subtree: true });
  }

  window.addEventListener('hashchange', openAnchor);
  markFailure();
  openAnchor();
})();
