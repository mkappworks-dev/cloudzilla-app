(function () {
  var dlg = document.getElementById('command-palette');
  if (!dlg) return;

  var input = dlg.querySelector('[data-palette-input]');
  var list = dlg.querySelector('[data-palette-list]');
  var chipEl = dlg.querySelector('[data-palette-chip]');
  var tpl = function (name) {
    return dlg.querySelector('template[data-palette-' + name + ']').content.firstElementChild;
  };
  var MAX_RECENTS = 8;
  var LIST_PAD = 8; // the list's p-2
  var PAGES_PREVIEW = 6;
  var PREFIXES = '>#@/';
  var RECENT_ICON = { repo: 'code', issue: 'issues', pull: 'pull_requests' };
  var ownerScope = dlg.dataset.owner || '';
  var repoScope = dlg.dataset.repo ? ownerScope + '/' + dlg.dataset.repo : '';
  var REMOTE_DEBOUNCE_MS = 150;
  var REMOTE_MIN_CHARS = 2;
  var REMOTE_MODES = { '': '', '#': 'issues', '@': 'people' };
  var storageKey = dlg.dataset.userId ? 'cz-recents:' + dlg.dataset.userId : '';

  var icons = {};
  dlg.querySelectorAll('[data-palette-icons] [data-icon]').forEach(function (el) {
    icons[el.dataset.icon] = el.firstElementChild;
  });
  var pages = Array.prototype.map.call(dlg.querySelectorAll('[data-palette-pages] [data-title]'), function (el) {
    return {
      kind: 'page',
      title: el.dataset.title,
      href: el.dataset.href,
      hint: el.dataset.hint || '',
      icon: el.dataset.icon,
      mode: el.dataset.mode || '',
      everywhere: el.hasAttribute('data-everywhere'),
      action: el.dataset.action || '',
    };
  });

  var sections = [];
  dlg.querySelectorAll('[data-palette-sections] > div').forEach(function (g) {
    Array.prototype.forEach.call(g.children, function (el) {
      sections.push({
        row: { kind: 'page', title: el.dataset.t, href: g.dataset.base + el.dataset.p, hint: g.dataset.place, icon: 'settings' },
        label: words(el.dataset.t),
        also: words(el.dataset.also),
        place: words(g.dataset.place),
        scope: g.dataset.scope,
      });
    });
  });

  var scopes = [];
  var level = 0;
  var active = 0;
  var auto = true;
  // Server rows for the current query; kept across keystrokes so the list does not blink while the next fetch runs.
  var remoteNodes = [];
  var remoteKey = '';
  var remoteTimer = 0;
  var remoteCtrl = null;
  var remoteLoading = false;

  function readRecents() {
    if (!storageKey) return [];
    try {
      var v = JSON.parse(localStorage.getItem(storageKey) || '[]');
      return Array.isArray(v) ? v.slice(0, MAX_RECENTS) : [];
    } catch (e) {
      return [];
    }
  }
  // Recents saved before the repository joined the hint carry only "#25"; the repository is in the link.
  function recentHint(r) {
    var m = /^#\d+$/.test(r.hint || '') && /^\/([^/]+\/[^/]+)\/(?:issues|pulls)\//.exec(r.href);
    return m ? r.hint + ' · ' + decodeURIComponent(m[1]) : r.hint;
  }
  function writeRecents(items) {
    try {
      localStorage.setItem(storageKey, JSON.stringify(items));
    } catch (e) {}
  }
  var visited = '';
  function recordVisit() {
    var d = document.getElementById('main-content').dataset;
    if (!storageKey || !d.visitUrl || d.visitUrl === visited) return;
    visited = d.visitUrl;
    var visit = { kind: d.visitKind, title: d.visitTitle, href: d.visitUrl, hint: d.visitNumber ? '#' + d.visitNumber + (repoScope ? ' · ' + repoScope : '') : 'Repository' };
    var items = readRecents().filter(function (r) { return r.href !== visit.href; });
    items.unshift(visit);
    writeRecents(items.slice(0, MAX_RECENTS));
  }
  // The key is per user id, so another account on this browser never sees these; sign-out still wipes them.
  document.querySelectorAll('form[data-palette-signout]').forEach(function (f) {
    f.addEventListener('submit', function () {
      try {
        if (storageKey) localStorage.removeItem(storageKey);
      } catch (e) {}
    });
  });
  // The list holds titles, and a deleted item's must not live on in it.
  var gone = document.querySelector('[data-palette-forget]');
  if (gone) writeRecents(readRecents().filter(function (r) { return r.href !== gone.dataset.paletteForget; }));
  recordVisit();
  document.addEventListener('htmx:after:swap', recordVisit);

  function matches(row, t) {
    return (row.title + ' ' + row.hint).toLowerCase().indexOf(t) !== -1;
  }

  function words(text) {
    return text.toLowerCase().split(/[^\p{L}\p{N}]+/u).filter(Boolean);
  }

  // Tab can move the scope to another repository, whose settings the page doesn't list. A repository keeps the settings of
  // its organization.
  function sectionInScope(s) {
    var scope = scopes[level];
    return !scope || !s.scope || s.scope === scope || s.scope.indexOf(scope + '/') === 0 || scope.indexOf(s.scope + '/') === 0;
  }

  var MAX_SECTION_ROWS = 5;
  var SECTION_MIN_CHARS = 2;
  // Every typed word must start a word of the section, and one of them a word of its label or other names: the place
  // alone would list every section for "settings".
  function sectionRows(t, all) {
    var typed = words(t);
    if (!typed.some(function (w) { return w.length >= SECTION_MIN_CHARS; })) return [];
    function startsIn(list) {
      return function (w) { return list.some(function (x) { return x.indexOf(w) === 0; }); };
    }
    var byLabel = [];
    var byOther = [];
    sections.forEach(function (s) {
      if (!sectionInScope(s)) return;
      if (!typed.every(startsIn(s.label.concat(s.also, s.place)))) return;
      if (typed.some(startsIn(s.label))) byLabel.push(s.row);
      else if (typed.some(startsIn(s.also))) byOther.push(s.row);
    });
    var rows = byLabel.concat(byOther);
    return all ? rows : rows.slice(0, MAX_SECTION_ROWS);
  }

  var MAX_FILE_ROWS = 50;
  // Per repository, for one palette open: { files: [{ path, lower }], ref, truncated, failed } once loaded.
  var fileLists = {};

  function fileScopeKey() {
    return repoScopeActive() ? scopes[level] : '';
  }

  function loadFiles() {
    var key = fileScopeKey();
    if (prefixOf(input.value) !== '/' || !key || fileLists[key]) return;
    var entry = (fileLists[key] = { files: [], loading: true });
    var parts = key.split('/');
    var params = new URLSearchParams({ owner: parts[0], repo: parts[1] });
    fetch('/search/palette/files?' + params.toString(), { headers: { Accept: 'application/json' } })
      .then(function (res) {
        if (!res.ok) throw new Error(String(res.status));
        return res.json();
      })
      .then(function (data) {
        entry.ref = data.ref;
        entry.truncated = !!data.truncated;
        entry.files = (data.files || []).map(function (p) { return { path: p, lower: p.toLowerCase() }; });
      })
      .catch(function () { entry.failed = true; })
      .then(function () {
        entry.loading = false;
        if (fileLists[key] === entry) render();
      });
  }

  function fileScore(f, q) {
    var base = f.lower.slice(f.lower.lastIndexOf('/') + 1);
    var i = base.indexOf(q);
    if (i !== -1) return 3000 - i - (base.length - q.length) * 0.1;
    i = f.lower.indexOf(q);
    if (i !== -1) return 2000 - i * 0.1 - f.lower.length * 0.01;
    var first = -1;
    var pos = -1;
    for (var k = 0; k < q.length; k++) {
      pos = f.lower.indexOf(q[k], pos + 1);
      if (pos === -1) return -1;
      if (first === -1) first = pos;
    }
    return 1000 - (pos - first) - f.lower.length * 0.01;
  }

  function escapePath(p) {
    return p.split('/').map(encodeURIComponent).join('/');
  }

  function fileRows(entry, key, q) {
    var parts = key.split('/');
    var prefix = '/' + encodeURIComponent(parts[0]) + '/' + encodeURIComponent(parts[1]) + '/blob/' + escapePath(entry.ref) + '/';
    var hits = entry.files;
    if (q) {
      hits = entry.files
        .map(function (f) { return { f: f, s: fileScore(f, q) }; })
        .filter(function (h) { return h.s >= 0; })
        .sort(function (a, b) { return b.s - a.s; })
        .map(function (h) { return h.f; });
    }
    return hits.slice(0, MAX_FILE_ROWS).map(function (f) {
      var cut = f.path.lastIndexOf('/');
      return { kind: 'file', title: f.path.slice(cut + 1), hint: cut === -1 ? '' : f.path.slice(0, cut), href: prefix + escapePath(f.path), icon: 'file' };
    });
  }

  function remoteGroups(p, t) {
    if (p !== '/') return [];
    var key = fileScopeKey();
    var entry = key && fileLists[key];
    if (!entry || !entry.ref) return [];
    return [['Files', fileRows(entry, key, t.replace(/\s+/g, ''))]];
  }

  function remoteRequest() {
    var v = input.value;
    var p = prefixOf(v);
    if (!(p in REMOTE_MODES)) return null;
    var q = v.slice(p.length).trim();
    // Empty inside a repository asks for its latest open issues and pull requests.
    var browse = !q && p !== '@' && repoScopeActive();
    if (!browse && q.length < REMOTE_MIN_CHARS && !/^\d+$/.test(q)) return null;
    var parts = (scopes[level] || '').split('/');
    var params = new URLSearchParams({ q: q, mode: REMOTE_MODES[p], owner: parts[0] || '', repo: parts[1] || '' });
    return '/search/palette?' + params.toString();
  }

  function setRemote(html) {
    remoteLoading = false;
    var holder = document.createElement('div');
    holder.innerHTML = html;
    remoteNodes = Array.prototype.slice.call(holder.children);
    render();
  }

  function tooManySearches() {
    var note = tpl('note').cloneNode(true);
    note.textContent = 'Too many searches — try again in a moment.';
    remoteLoading = false;
    remoteNodes = [note];
    render();
  }

  function fetchRemote(url) {
    remoteCtrl = new AbortController();
    var ctrl = remoteCtrl;
    fetch(url, { signal: ctrl.signal, headers: { Accept: 'text/html' } })
      .then(function (res) {
        if (res.status === 429) return tooManySearches();
        if (!res.ok) return setRemote('');
        return res.text().then(setRemote);
      })
      .catch(function () {
        if (ctrl !== remoteCtrl) return;
        remoteLoading = false;
        render();
      });
  }

  function scheduleRemote() {
    clearTimeout(remoteTimer);
    if (remoteCtrl) remoteCtrl.abort();
    remoteCtrl = null;
    var url = remoteRequest();
    // Rows from another mode or scope would be wrong under the new heading, so only same-key rows stay while loading.
    var key = url ? url.replace(/q=[^&]*&/, '') : '';
    if (key !== remoteKey) remoteNodes = [];
    remoteKey = key;
    remoteLoading = !!url;
    if (!url) return;
    remoteTimer = setTimeout(function () { fetchRemote(url); }, REMOTE_DEBOUNCE_MS);
  }

  // A new query, mode or scope; render() alone is for changes that keep the server rows valid.
  function refresh() {
    scheduleRemote();
    loadFiles();
    render();
  }

  function prefixOf(v) {
    return v && PREFIXES.indexOf(v[0]) !== -1 ? v[0] : '';
  }

  function groups() {
    var v = input.value;
    var p = prefixOf(v);
    var t = v.slice(p.length).trim().toLowerCase();
    var pageRows = pages.filter(function (r) { return matches(r, t); });
    if (p === '>') return [['Settings', sectionRows(t, true)], ['Pages', pageRows]];
    if (p) return remoteGroups(p, t);
    if (!t) {
      var recent = readRecents().filter(inScope).map(function (r) {
        return { kind: r.kind, title: r.title, href: r.href, hint: recentHint(r), icon: RECENT_ICON[r.kind] || 'code' };
      });
      return [['Recent', recent], ['Pages', pages.slice(0, PAGES_PREVIEW)]];
    }
    return [['Settings', sectionRows(t)], ['Pages', pageRows]];
  }

  function inScope(r) {
    var scope = scopes[level];
    if (!scope) return true;
    var path = r.href.split(/[?#]/)[0];
    return path === '/' + scope || path.indexOf('/' + scope + '/') === 0;
  }

  function searchTarget(q) {
    var scope = scopes[level];
    if (repoScopeActive()) return { href: '/search/code?' + new URLSearchParams({ q: q, repo: scope }), hint: 'Search code in ' + scope };
    if (scope) return { href: '/' + encodeURIComponent(scope) + '?' + new URLSearchParams({ tab: 'repositories', q: q }), hint: 'Search ' + scope + '’s repositories' };
    return { href: '/search?q=' + encodeURIComponent(q), hint: 'Search all of Cloudzilla' };
  }

  function searchQuery() {
    var v = input.value;
    var p = prefixOf(v);
    if (p === '/' || p === '>') return '';
    return v.slice(p.length).trim();
  }

  function fill(node, row) {
    var a = node.cloneNode(true);
    a.href = row.href;
    a.dataset.kind = row.kind;
    a.dataset.title = row.title;
    a.dataset.hint = row.hint || '';
    if (row.mode) a.dataset.mode = row.mode;
    if (row.everywhere) a.dataset.everywhere = '';
    if (row.action) a.dataset.action = row.action;
    var icon = a.querySelector('[data-slot=icon]');
    if (icon && icons[row.icon]) icon.replaceChildren(icons[row.icon].cloneNode(true));
    a.querySelector('[data-slot=title]').textContent = row.title;
    var hint = a.querySelector('[data-slot=hint]');
    if (hint) hint.textContent = row.hint || '';
    return a;
  }

  function render() {
    chipEl.textContent = scopes[level];
    chipEl.classList.toggle('hidden', !level);
    if (!level) input.placeholder = 'Search or jump to…';
    else if (scopes[level] === repoScope) input.placeholder = 'Search this repository…';
    else input.placeholder = 'Search ' + scopes[level] + '…';

    var frag = document.createDocumentFragment();
    var n = 0;
    var q = searchQuery();
    if (q) {
      var s = tpl('search').cloneNode(true);
      var target = searchTarget(q);
      s.href = target.href;
      s.querySelector('[data-slot=scope]').textContent = target.hint;
      s.dataset.kind = 'search';
      s.querySelector('[data-slot=title]').textContent = q;
      frag.appendChild(s);
      n++;
    }
    function addGroup(g) {
      if (!g[1].length) return;
      var h = tpl('heading').cloneNode(true);
      h.textContent = g[0] === 'Recent' && level ? 'Recent in ' + scopes[level] : g[0];
      frag.appendChild(h);
      g[1].forEach(function (row) {
        frag.appendChild(fill(tpl('row'), row));
        n++;
      });
    }
    var gs = groups();
    // Above the server rows: with nothing typed the viewer's own recents, else the settings, which would otherwise be
    // pushed out of sight when those rows arrive.
    function onTop(g) { return g[0] === 'Recent' || g[0] === 'Settings'; }
    gs.filter(onTop).forEach(addGroup);
    var recentHrefs = {};
    if (!input.value) {
      gs.filter(function (g) { return g[0] === 'Recent'; }).forEach(function (g) {
        g[1].forEach(function (r) { recentHrefs[r.href] = true; });
      });
    }
    var pendingHeading = null;
    remoteNodes.forEach(function (node) {
      var c = node.cloneNode(true);
      var role = c.getAttribute('role');
      if (role === 'presentation') {
        pendingHeading = c;
        return;
      }
      if (role === 'option') {
        if (recentHrefs[c.getAttribute('href')]) return;
        if (pendingHeading) frag.appendChild(pendingHeading);
        pendingHeading = null;
        n++;
      }
      var icon = c.querySelector('[data-slot=icon][data-icon]');
      if (icon && icons[icon.dataset.icon]) icon.replaceChildren(icons[icon.dataset.icon].cloneNode(true));
      frag.appendChild(c);
    });
    gs.filter(function (g) { return !onTop(g); }).forEach(addGroup);
    var entry = prefixOf(input.value) === '/' && fileLists[fileScopeKey()];
    if (entry && (entry.truncated || entry.failed)) {
      var note = tpl('note').cloneNode(true);
      note.textContent = entry.failed ? 'Could not load the files.' : 'Showing the first ' + entry.files.length + ' files.';
      frag.appendChild(note);
    }
    if (q && n === 1 && !remoteLoading) {
      var none = tpl('note').cloneNode(true);
      none.textContent = 'No direct matches.';
      frag.appendChild(none);
    }
    if (!n && !(entry && entry.loading)) {
      var e = tpl('empty').cloneNode(true);
      e.textContent = input.value[0] === '/' && !repoScopeActive() ? 'Open a repository to search its files.' : 'No results found.';
      frag.appendChild(e);
    }
    list.replaceChildren(frag);
    fitRows();
    sync();
    settleRows();
  }

  // Shortens the list to end on a whole row, so the footer never cuts one in half.
  function fitRows() {
    list.style.maxHeight = '';
    if (list.scrollHeight <= list.clientHeight) return;
    list.style.maxHeight = lastRowEnd(0) + LIST_PAD + 'px';
  }

  function lastRowEnd(top) {
    var origin = list.getBoundingClientRect().top - list.scrollTop;
    var limit = top + list.clientHeight - LIST_PAD;
    var end = limit;
    options().forEach(function (o) {
      var bottom = o.getBoundingClientRect().bottom - origin;
      if (bottom <= limit + 1) end = bottom;
    });
    return end;
  }

  // Moving up aligns the list's top edge, which can leave a cut row at the bottom one.
  function settleRows() {
    if (active === 0) list.scrollTop = 0;
    else list.scrollTop -= list.scrollTop + list.clientHeight - LIST_PAD - lastRowEnd(list.scrollTop);
  }

  function repoScopeActive() {
    return scopes[level] && scopes[level].indexOf('/') !== -1;
  }

  function options() {
    return list.querySelectorAll('[role=option]');
  }

  // The typed text is row 0, so Enter searches for it unless the text is exactly a repository, user, organization or
  // issue/PR number that is listed; Pages and files never count.
  function autoIndex(opts) {
    var ql = searchQuery().toLowerCase();
    if (!ql) return 0;
    for (var i = 0; i < opts.length; i++) {
      var d = opts[i].dataset;
      if (['repo', 'user', 'org', 'issue', 'pull'].indexOf(d.kind) === -1) continue;
      if ((d.title || '').toLowerCase() === ql || (d.hint || '').toLowerCase() === '#' + ql) return i;
    }
    return 0;
  }

  // Server rows are swapped in after render, so ids and selection are derived from the DOM each time.
  function sync() {
    var opts = options();
    if (auto) active = autoIndex(opts);
    if (active >= opts.length) active = 0;
    opts.forEach(function (o, i) {
      o.id = 'palette-opt-' + i;
      o.setAttribute('aria-selected', String(i === active));
    });
    if (opts.length) {
      input.setAttribute('aria-activedescendant', 'palette-opt-' + active);
      opts[active].scrollIntoView({ block: 'nearest' });
    } else {
      input.removeAttribute('aria-activedescendant');
    }
  }
  new MutationObserver(sync).observe(list, { childList: true });

  function open(opt, newTab) {
    if (!opt) return;
    if (opt.dataset.action === 'theme') {
      dlg.close();
      document.getElementById('theme-toggle').click();
      return;
    }
    if (newTab) {
      window.open(opt.href, '_blank', 'noopener');
      return;
    }
    // Only the #anchor changes, so no page load would close the palette.
    if (opt.hash && opt.pathname === location.pathname && opt.search === location.search) dlg.close();
    location.href = opt.href;
  }

  function resetScopes() {
    scopes = [''];
    if (ownerScope) scopes.push(ownerScope);
    if (repoScope) scopes.push(repoScope);
    level = scopes.length - 1;
  }

  // Reset on open, not on close: Chrome can deliver `close` after a quick reopen and wipe the new query.
  function openPalette(q) {
    resetScopes();
    input.value = q || '';
    auto = true;
    remoteNodes = [];
    fileLists = {};
    refresh();
    if (!dlg.open) dlg.showModal();
    // The rows above were laid out while the dialog was closed and had no height.
    fitRows();
    settleRows();
    input.focus();
  }

  function move(delta) {
    var n = options().length;
    if (!n) return;
    auto = false;
    active = (active + delta + n) % n;
    sync();
    settleRows();
  }

  function narrow(opt) {
    var title = opt.dataset.title;
    if (opt.dataset.mode) {
      if ('everywhere' in opt.dataset) {
        scopes = [''];
        level = 0;
      }
      input.value = opt.dataset.mode;
    } else if (opt.dataset.kind === 'repo') {
      scopes = ['', title.split('/')[0], title];
      level = 2;
      input.value = '';
    } else if (opt.dataset.kind === 'user' || opt.dataset.kind === 'org') {
      scopes = ['', title];
      level = 1;
      input.value = '';
    } else {
      return;
    }
    auto = true;
    refresh();
  }

  input.addEventListener('input', function () {
    auto = true;
    refresh();
  });
  input.addEventListener('keydown', function (e) {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      move(e.key === 'ArrowDown' ? 1 : -1);
    } else if (e.key === 'Enter') {
      e.preventDefault();
      var opt = options()[active];
      if (opt) open(opt, e.metaKey || e.ctrlKey);
    } else if (e.key === 'Backspace' && !input.value && level) {
      e.preventDefault();
      level--;
      auto = true;
      refresh();
    } else if (e.key === 'Tab') {
      // Tab searches inside the highlighted row; on a row with nothing inside it, focus must stay in the field.
      e.preventDefault();
      var cur = options()[active];
      if (cur) narrow(cur);
    }
  });
  list.addEventListener('mousemove', function (e) {
    var opt = e.target.closest('[role=option]');
    if (!opt) return;
    var i = Array.prototype.indexOf.call(options(), opt);
    if (i !== active) {
      auto = false;
      active = i;
      sync();
    }
  });
  list.addEventListener('click', function (e) {
    var opt = e.target.closest('[role=option]');
    if (!opt) return;
    e.preventDefault();
    open(opt, e.metaKey || e.ctrlKey);
  });
  dlg.addEventListener('click', function (e) {
    if (e.target === dlg || e.target.closest('[data-palette-close]')) dlg.close();
  });

  var apple = /Mac|iPhone|iPad/.test(navigator.platform);
  document.querySelectorAll('[data-palette-open]').forEach(function (btn) {
    btn.addEventListener('click', function () { openPalette(''); });
    if (apple) btn.setAttribute('aria-keyshortcuts', 'Meta+K /');
    var mod = btn.querySelector('[data-palette-mod]');
    if (mod && apple) mod.textContent = '⌘';
  });

  document.addEventListener('keydown', function (e) {
    if ((e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === 'k') {
      e.preventDefault();
      if (dlg.open) dlg.close();
      else openPalette('');
      return;
    }
    if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey || dlg.open || (window.CzShortcuts && CzShortcuts.off())) return;
    var t = e.target;
    if (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName)) return;
    e.preventDefault();
    openPalette('');
  });
})();
