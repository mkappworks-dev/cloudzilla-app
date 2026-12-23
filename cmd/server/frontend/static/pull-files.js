// The Files changed tab: which files and which layout are on screen, the side panel's files and comments, viewed marks.
(function () {
  if (window.czPullFiles) { window.czPullFiles.start(); return; }
  var narrow = matchMedia('(width < 64rem)');
  var spy = null;

  function el(id) { return document.getElementById(id); }
  // Commit pages have a #diff-root too, without the panel.
  function root() { return el('diff-files-outline') && el('diff-root'); }
  function all(selector, scope) { return Array.from((scope || root()).querySelectorAll(selector)); }
  function store(key, value) { try { localStorage.setItem(key, value); } catch (e) {} }
  function load(key) { try { return localStorage.getItem(key); } catch (e) { return null; } }
  function plural(n, one, many) { return n + ' ' + (n === 1 ? one : many); }

  // Files

  function files() { return all('.diff-file'); }
  function active() { return root().querySelector('.diff-file[data-active]'); }
  function single() { return 'single' in root().dataset; }
  function onlySince() { return 'only' in root().dataset; }
  function shown() { return onlySince() ? files().filter(function (s) { return 'since' in s.dataset; }) : files(); }
  function rowsOf(section) { return all('#outline-files a[href="#' + section.id + '"]'); }

  function setCollapsed(section, collapsed) {
    section.querySelector('.diff-file-body').classList.toggle('hidden', collapsed);
    section.querySelector('.diff-file-caret').style.transform = collapsed ? 'rotate(-90deg)' : '';
    section.querySelector('.diff-file-toggle').setAttribute('aria-expanded', !collapsed);
  }

  function setActive(section) {
    files().forEach(function (s) { s.toggleAttribute('data-active', s === section); });
    all('#outline-files a').forEach(function (a) {
      if (a.hash === '#' + section.id) a.setAttribute('aria-current', 'true');
      else a.removeAttribute('aria-current');
    });
    showNav();
  }

  function showNav() {
    var list = shown(), at = list.indexOf(active()), nav = el('diff-file-nav');
    nav.hidden = !single();
    el('diff-file-position').textContent = 'File ' + (at + 1) + ' of ' + list.length;
    all('[data-file-step]', nav).forEach(function (b) {
      var to = list[at + +b.dataset.fileStep];
      b.disabled = !to;
      b.title = to ? to.dataset.path : '';
    });
    // Conversations on files that left the diff sit above the first one.
    var detached = el('diff-detached');
    if (detached) detached.hidden = single() && at > 0;
  }

  function toTop() {
    if (root().getBoundingClientRect().top < 0) root().scrollIntoView();
  }

  function reveal(section) {
    if (shown().indexOf(section) < 0) setOnly(false);
    if (section !== active()) setActive(section);
    if (section.querySelector('.diff-file-body').classList.contains('hidden')) setCollapsed(section, false);
  }

  function followHash() {
    if (!root() || location.hash.length < 2) return;
    // A file's anchor holds %2F as written, and a browser may escape other characters of it.
    var target = el(location.hash.slice(1));
    if (!target) try { target = el(decodeURIComponent(location.hash.slice(1))); } catch (e) {}
    if (!target) return;
    var section = target.closest('.diff-file');
    if (section) reveal(section);
    else if (target.closest('#diff-detached')) setActive(files()[0]);
    else return;
    if (!target.matches('tr[data-thread]')) return target.scrollIntoView();
    stepAt = target.id;
    showStep();
  }

  function watchScroll() {
    if (spy) spy.disconnect();
    spy = new IntersectionObserver(function (entries) {
      if (!root() || single()) return;
      entries.forEach(function (e) { if (e.isIntersecting) setActive(e.target); });
    }, { rootMargin: '-8% 0px -82% 0px' });
    files().forEach(function (s) { spy.observe(s); });
  }

  // Viewed marks

  function setViewState(section, state) {
    section.dataset.viewState = state;
    section.querySelector('.diff-viewed-box').checked = state === 'viewed';
    var pill = section.querySelector('.diff-changed-pill');
    pill.classList.toggle('hidden', state !== 'changed');
    pill.classList.toggle('inline-flex', state === 'changed');
    section.querySelector('.diff-file-toggle > span').classList.toggle('text-muted-foreground', state === 'viewed');
    rowsOf(section).forEach(function (a) { a.dataset.view = state; });
    setCollapsed(section, state === 'viewed');
    var total = all('.diff-viewed-box').length, done = all('.diff-viewed-box:checked').length;
    el('diff-viewed-count').textContent = done + ' of ' + total + ' viewed';
    el('diff-viewed-bar').style.width = Math.floor(done * 100 / total) + '%';
    el('diff-viewed-bar').parentNode.setAttribute('aria-valuenow', done);
  }

  // Layout

  function press(id, on) {
    el(id).setAttribute('aria-pressed', on);
    all('[data-diff-opt="' + id + '"]').forEach(function (item) { item.setAttribute('aria-checked', on); });
  }
  function pressed(id) { return el(id).getAttribute('aria-pressed') === 'true'; }

  function setView(view) {
    root().dataset.view = view;
    press('diff-view-unified', view === 'unified');
    press('diff-view-split', view === 'split');
  }
  function setSingle(on) {
    root().toggleAttribute('data-single', on);
    press('diff-single-file', on);
    showNav();
  }
  function setWrap(on) {
    root().classList.toggle('wrap-lines', on);
    if (window.czDiffWrap) window.czDiffWrap();
    press('diff-wrap-toggle', on);
  }
  function setFileLayout(tree) {
    el('diff-files-list').classList.toggle('hidden', tree);
    el('diff-files-tree').classList.toggle('hidden', !tree);
    press('diff-files-list-btn', !tree);
    press('diff-files-tree-btn', tree);
  }

  var toggles = {
    // The layout is shared with commit pages (commit-diff.js) under one key.
    'diff-view-unified': function () { store('cz:diff-view', 'unified'); setView('unified'); },
    'diff-view-split': function () { store('cz:diff-view', 'split'); setView('split'); },
    'diff-ws-toggle': function (on) { root().classList.toggle('hide-ws', on); press('diff-ws-toggle', on); },
    'diff-wrap-toggle': function (on) { store('cz:pr-files:wrap', on ? 'on' : 'off'); setWrap(on); },
    'diff-comments-toggle': function (on) {
      store('cz:pr-files:fold', on ? 'on' : 'off');
      press('diff-comments-toggle', on);
      window.czThreadFold.setAll(on);
    },
    'diff-single-file': function (on) {
      store('cz:pr-files:single', on ? 'on' : 'off');
      var section = active(), card = root().querySelector('[data-float]');
      if (on && card) setActive(card.closest('.diff-file'));
      setSingle(on);
      if (on) toTop(); else section.scrollIntoView();
    },
    'diff-files-since': function (on) { setOnly(on); toTop(); },
    'diff-files-list-btn': function () { store('cz:pr-files:layout', 'list'); setFileLayout(false); },
    'diff-files-tree-btn': function () { store('cz:pr-files:layout', 'tree'); setFileLayout(true); },
  };

  // Below lg the panel sits above the diff, so it starts folded and folds again after a jump. Phones drop the folded box
  // too, leaving its toggle in the toolbar, so the first diff line makes the first screen.
  function setPanelOpen(open) {
    el('diff-files-body').classList.toggle('max-lg:hidden', !open);
    el('diff-files-outline').classList.toggle('max-sm:hidden', !open);
    el('diff-files-toggle').setAttribute('aria-expanded', open);
    el('diff-files-phone-toggle').setAttribute('aria-expanded', open);
    el('diff-files-caret').classList.toggle('-rotate-90', !open);
  }
  function panelOpen() { return el('diff-files-toggle').getAttribute('aria-expanded') === 'true'; }

  function selectTab(tab) {
    all('[role=tab]').forEach(function (t) {
      t.setAttribute('aria-selected', t === tab);
      t.tabIndex = t === tab ? 0 : -1;
      el(t.getAttribute('aria-controls')).hidden = t !== tab;
    });
    el('diff-files-layout').classList.toggle('invisible', tab.id !== 'outline-tab-files');
    if (narrow.matches && !panelOpen()) setPanelOpen(true);
  }

  // Only the files that changed since the viewer's review.
  function setOnly(on) {
    if (!el('diff-files-since')) return;
    root().toggleAttribute('data-only', on);
    press('diff-files-since', on);
    filterFiles();
    if (shown().indexOf(active()) < 0) setActive(shown()[0]); else showNav();
  }

  function filterFiles() {
    var q = el('diff-files-search').value.trim().toLowerCase(), left = 0;
    all('#outline-files li[data-path]').forEach(function (li) {
      li.hidden = (onlySince() && !('since' in li.dataset)) || li.dataset.path.toLowerCase().indexOf(q) < 0;
      if (!li.hidden) left++;
    });
    all('#diff-files-tree li[data-folder]').forEach(function (li) { li.hidden = !li.querySelector('li[data-path]:not([hidden])'); });
    el('diff-files-none').textContent = left ? '' : 'No files match.';
  }

  // Conversations

  function threads(scope) { return all('tr[data-thread]', scope); }
  function isOpen(tr) { return tr.dataset.thread === 'open'; }

  // Must match prCommentsBadge in pr_files.templ.
  function badge(row, list) {
    var b = row.querySelector('[data-comments-badge]'), open = list.filter(isOpen).length;
    b.hidden = !list.length;
    b.toggleAttribute('data-open', open > 0);
    b.querySelector('[data-n]').textContent = open || list.length;
    b.querySelector('[data-label]').textContent = open ? plural(open, 'unresolved conversation', 'unresolved conversations')
      : plural(list.length, 'conversation', 'conversations') + ', none open';
  }

  function folderBadges() {
    all('.diff-tree-folder').forEach(function (b) {
      var inside = b.getAttribute('aria-expanded') === 'true' ? [] : all('a', b.nextElementSibling).flatMap(function (a) {
        return threads(el(a.hash.slice(1))).filter(isOpen);
      });
      badge(b, inside);
    });
  }

  var STATES = { open: 'Unresolved', pending: 'Pending', resolved: 'Resolved' };

  function commentRow(tr) {
    var d = tr.dataset, replies = d.comments - 1, open = isOpen(tr);
    var li = document.createElement('li');
    li.innerHTML = '<a class="flex flex-col gap-0.5 rounded-md px-2 py-1.5 hover:bg-accent focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring">'
      + '<span class="flex items-center gap-1.5 text-xs"><span data-at class="font-mono font-medium text-foreground"></span><span data-state class="ml-auto shrink-0"></span></span>'
      + '<span data-text class="line-clamp-2 wrap-anywhere text-[12.5px]"></span><span data-by class="text-xs text-muted-foreground"></span></a>';
    var a = li.firstElementChild;
    function put(name, text, muted) {
      var part = a.querySelector('[data-' + name + ']');
      part.textContent = text;
      if (muted) part.classList.add('text-muted-foreground');
    }
    a.href = '#' + tr.id;
    put('at', (d.place.indexOf('-') < 0 ? 'Line ' : 'Lines ') + d.place);
    put('state', open && 'outdated' in d ? 'Outdated' : STATES[d.thread], !open);
    put('text', d.text, !open);
    put('by', d.by + (replies > 0 ? ' · ' + plural(replies, 'reply', 'replies') : ''));
    return li;
  }

  function listComments(rows) {
    var panel = el('outline-comments');
    panel.replaceChildren();
    var byPath = new Map();
    rows.forEach(function (tr) { byPath.set(tr.dataset.path, (byPath.get(tr.dataset.path) || []).concat(tr)); });
    byPath.forEach(function (list, path) {
      var group = document.createElement('section');
      group.innerHTML = '<h3 class="mb-1 px-2 truncate font-mono text-xs text-muted-foreground"></h3><ul class="flex flex-col gap-0.5"></ul>';
      group.firstElementChild.textContent = group.firstElementChild.title = path;
      list.sort(function (a, b) { return isOpen(b) - isOpen(a); });
      group.lastElementChild.append.apply(group.lastElementChild, list.map(commentRow));
      panel.append(group);
    });
    if (rows.length) return;
    var none = document.createElement('p');
    none.className = 'px-2 text-[12.5px] text-muted-foreground';
    none.textContent = 'No comments on the code yet.' + (root().querySelector('.line-comment-button') ? ' Hover a line and use + to start one.' : '');
    panel.append(none);
  }

  function syncThreads() {
    if (!root()) return;
    var rows = threads(), open = rows.filter(isOpen).length;
    files().forEach(function (section) {
      var mine = threads(section);
      rowsOf(section).forEach(function (a) { badge(a, mine); });
    });
    folderBadges();
    var total = root().querySelector('[data-comment-total]');
    total.textContent = rows.length;
    total.toggleAttribute('data-open', open > 0);
    showStep();
    listComments(rows);
  }

  // Stepping through the unresolved conversations. By id, because an answer replaces the row.
  var stepAt = '';

  function showStep() {
    if (!el('unresolved-summary')) return;
    var open = threads().filter(isOpen), at = open.indexOf(el(stepAt)), placed = at >= 0 && open.length > 1;
    el('unresolved-summary').hidden = !open.length;
    el('unresolved-arrows').hidden = open.length < 2;
    el('unresolved-total').textContent = placed ? at + 1 + ' of ' + open.length : open.length;
    el('unresolved-word').toggleAttribute('data-placed', placed);
  }

  function step(by) {
    var from = el(stepAt);
    // The last one may have been resolved since, so its place on the page counts and not its place among the open ones.
    var open = threads().filter(isOpen), ahead = from ? open.filter(function (tr) {
      return from.compareDocumentPosition(tr) & (by > 0 ? Node.DOCUMENT_POSITION_FOLLOWING : Node.DOCUMENT_POSITION_PRECEDING);
    }) : [];
    var pool = ahead.length ? ahead : open;
    if (pool.length) jump(pool[by > 0 ? 0 : pool.length - 1]);
  }

  // The hash opens the conversation (LineThread listens for it). Setting it again to the same value does nothing.
  function jump(tr) {
    if (location.hash === '#' + tr.id) history.replaceState(null, '', location.pathname + location.search);
    location.hash = tr.id;
  }

  document.addEventListener('click', function (e) {
    if (!root()) return;
    var at = e.target.closest('#diff-root button, #diff-root a, #diff-root .diff-file-header');
    if (!at) return;
    if (toggles[at.id]) return toggles[at.id](!pressed(at.id));
    if (at.dataset.diffOpt) return el(at.dataset.diffOpt).click();
    if (at.id === 'diff-files-toggle' || at.id === 'diff-files-phone-toggle') return setPanelOpen(!panelOpen());
    if (at.matches('[role=tab]')) return selectTab(at);
    if (at.matches('.diff-tree-folder')) {
      var folded = at.getAttribute('aria-expanded') === 'true';
      at.setAttribute('aria-expanded', !folded);
      at.nextElementSibling.classList.toggle('hidden', folded);
      return folderBadges();
    }
    if (at.dataset.threadStep) return step(+at.dataset.threadStep);
    if (at.dataset.fileStep) {
      var list = shown();
      setActive(list[list.indexOf(active()) + +at.dataset.fileStep]);
      return toTop();
    }
    if (at.matches('.diff-file-toggle, .diff-file-header')) {
      if (e.target.closest('label')) return;
      var section = at.closest('.diff-file');
      return setCollapsed(section, !section.querySelector('.diff-file-body').classList.contains('hidden'));
    }
    if (at.matches('#diff-files-body a[href^="#"]')) {
      if (at.closest('#outline-comments')) {
        e.preventDefault();
        jump(el(at.hash.slice(1)));
      } else {
        // Following the anchor would scroll the only file on screen under the tabs.
        if (single()) e.preventDefault();
        setActive(el(at.hash.slice(1)));
        if (single()) toTop();
      }
      if (narrow.matches) setPanelOpen(false);
    }
  });

  document.addEventListener('keydown', function (e) {
    var tab = e.target.closest('#diff-files-outline [role=tab]');
    if (!tab || (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight')) return;
    var other = all('[role=tab]').find(function (t) { return t !== tab; });
    selectTab(other);
    other.focus();
  });

  document.addEventListener('input', function (e) { if (e.target.id === 'diff-files-search') filterFiles(); });

  document.addEventListener('change', function (e) {
    if (!e.target.matches('.diff-viewed-box') || !root()) return;
    var section = e.target.closest('.diff-file'), viewed = e.target.checked;
    section.dataset.viewBefore = section.dataset.viewState;
    setViewState(section, viewed ? 'viewed' : '');
    section.querySelector(viewed ? '.diff-viewed-put' : '.diff-viewed-delete').click();
  });
  document.addEventListener('viewed-failed', function (e) { setViewState(e.target, e.target.dataset.viewBefore); });

  addEventListener('hashchange', followHash);
  document.addEventListener('htmx:after:swap', syncThreads);

  function start() {
    if (!root()) return;
    setView(root().dataset.view);
    setSingle(single());
    var wrap = load('cz:pr-files:wrap');
    setWrap(wrap ? wrap === 'on' : matchMedia('(width < 40rem)').matches);
    setFileLayout(load('cz:pr-files:layout') === 'tree');
    press('diff-comments-toggle', load('cz:pr-files:fold') === 'on');
    setActive(active());
    syncThreads();
    if (new URLSearchParams(location.search).get('show') === 'changed') setOnly(true);
    followHash();
    watchScroll();
  }

  window.czPullFiles = { start: start };
  start();
})();
