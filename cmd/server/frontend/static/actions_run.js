// Run page: log search, timestamps toggle, log windows, and opening the step that holds a #L<n> anchor.
(function () {
  var query = '';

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
        document.getElementById('job-log').replaceWith(next);
        var oldTail = document.getElementById('job-tail');
        if (oldTail) oldTail.remove();
        if (tail) {
          tail.removeAttribute('hx-swap-oob');
          document.getElementById('job-log').after(tail);
          if (window.htmx && htmx.process) htmx.process(tail);
        }
        applySearch();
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
    document.querySelectorAll('[data-line] mark').forEach(function (m) {
      m.replaceWith(document.createTextNode(m.textContent));
    });
    document.querySelectorAll('[data-line]').forEach(function (td) { td.normalize(); });
  }

  function applySearch() {
    clearMarks();
    var count = 0, q = query.toLowerCase();
    if (q) {
      document.querySelectorAll('[data-line]').forEach(function (td) {
        var walker = document.createTreeWalker(td, NodeFilter.SHOW_TEXT), nodes = [], n;
        while ((n = walker.nextNode())) nodes.push(n);
        nodes.forEach(function (node) {
          var t = node.nodeValue, lower = t.toLowerCase(), i = lower.indexOf(q);
          if (i < 0) return;
          var frag = document.createDocumentFragment(), last = 0;
          while (i >= 0) {
            frag.appendChild(document.createTextNode(t.slice(last, i)));
            var mark = document.createElement('mark');
            mark.className = 'bg-warning/30 text-foreground rounded-xs';
            mark.textContent = t.slice(i, i + q.length);
            frag.appendChild(mark);
            count++;
            last = i + q.length;
            i = lower.indexOf(q, last);
          }
          frag.appendChild(document.createTextNode(t.slice(last)));
          node.parentNode.replaceChild(frag, node);
        });
        var d = td.closest('details');
        if (d && td.querySelector('mark')) d.open = true;
      });
    }
    var c = document.querySelector('[data-match-count]');
    if (c) c.textContent = q ? count + (count === 1 ? ' match' : ' matches') : '';
  }

  document.addEventListener('input', function (e) {
    if (e.target.id !== 'log-search') return;
    query = e.target.value;
    applySearch();
  });

  // The toggle is an attribute on the Job, so rows a window load or the live tail adds follow it with no script.
  document.addEventListener('click', function (e) {
    var t = e.target.closest('[data-ts-toggle]');
    if (!t) return;
    var on = t.getAttribute('aria-pressed') !== 'true';
    t.setAttribute('aria-pressed', String(on));
    var job = document.getElementById('job');
    if (job) job.toggleAttribute('data-ts', on);
  });

  // The live tail appends rows under a search that is still active; mark them too.
  var steps = document.getElementById('job-steps');
  if (steps) {
    var observer = new MutationObserver(function () {
      if (!query) return;
      applySearch();
      // applySearch's own DOM edits are queued as records; dropping them stops the observer re-triggering itself.
      observer.takeRecords();
    });
    observer.observe(steps, { childList: true, subtree: true });
  }

  window.addEventListener('hashchange', openAnchor);
  openAnchor();
})();
