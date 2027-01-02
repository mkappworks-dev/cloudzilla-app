// What a pull request adds to diff-view.js: conversations, the changes since a review, ranges of commits and marks kept on
// the server.
(function () {
  if (window.czPullFiles) return;
  window.czPullFiles = true;
  var narrow = matchMedia('(width < 64rem)');
  var view = null;

  function el(id) { return document.getElementById(id); }
  function root() { return el('outline-comments') && el('diff-root'); }
  function all(selector, scope) { return Array.from((scope || root()).querySelectorAll(selector)); }
  function plural(n, one, many) { return n + ' ' + (n === 1 ? one : many); }
  function onlySince() { return 'only' in root().dataset; }

  function foldComments(on) {
    try { localStorage.setItem('cz:pr-files:fold', on ? 'on' : 'off'); } catch (e) {}
    el('diff-comments-toggle').setAttribute('aria-checked', on);
    window.czThreadFold.setAll(on);
  }

  function selectTab(tab) {
    all('#diff-files-outline [role=tab]').forEach(function (t) {
      t.setAttribute('aria-selected', t === tab);
      t.tabIndex = t === tab ? 0 : -1;
      el(t.getAttribute('aria-controls')).hidden = t !== tab;
    });
    el('diff-files-layout').classList.toggle('invisible', tab.id !== 'outline-tab-files');
    if (narrow.matches && !view.panelOpen()) view.setPanelOpen(true);
  }

  function setOnly(on) {
    root().toggleAttribute('data-only', on);
    if (!on) {
      el('diff-since').removeAttribute('data-on');
      if (el('diff-since-gone')) el('diff-since-gone').hidden = true;
      history.replaceState(history.state, '', location.pathname + location.hash);
    }
    view.filterFiles();
    if (view.shown().indexOf(view.active()) < 0) view.setActive(view.shown()[0]); else view.showNav();
  }

  function limitRange() {
    var from = el('diff-range-from'), to = el('diff-range-to');
    if (!from) return;
    var options = Array.from(to.options);
    options.forEach(function (o, i) { o.disabled = i < from.selectedIndex; });
    if (options[to.selectedIndex].disabled) to.selectedIndex = options.length - 1;
  }

  function threads(scope) { return all('tr[data-thread]', scope); }
  function isOpen(tr) { return tr.dataset.thread === 'open'; }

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
    none.textContent = 'old' in root().dataset ? 'Comments belong to the latest version, so none show here.' : 'No comments on the code yet.' + (root().querySelector('.line-comment-button') ? ' Hover a line and use + to start one.' : '');
    panel.append(none);
  }

  function syncThreads() {
    if (!root() || !view) return;
    var rows = threads(), open = rows.filter(isOpen).length;
    view.files().forEach(function (section) {
      var mine = threads(section);
      view.rowsOf(section).forEach(function (a) { badge(a, mine); });
    });
    folderBadges();
    var total = root().querySelector('[data-comment-total]');
    total.textContent = rows.length;
    total.toggleAttribute('data-open', open > 0);
    showStep();
    listComments(rows);
  }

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
    var open = threads().filter(isOpen), ahead = from ? open.filter(function (tr) {
      return from.compareDocumentPosition(tr) & (by > 0 ? Node.DOCUMENT_POSITION_FOLLOWING : Node.DOCUMENT_POSITION_PRECEDING);
    }) : [];
    var pool = ahead.length ? ahead : open;
    if (pool.length) jump(pool[by > 0 ? 0 : pool.length - 1]);
  }

  function jump(tr) {
    if (location.hash === '#' + tr.id) history.replaceState(null, '', location.pathname + location.search);
    location.hash = tr.id;
  }

  document.addEventListener('click', function (e) {
    if (!root() || !view) return;
    var at = e.target.closest('#diff-root button, #diff-root a');
    if (!at) return;
    if (at.id === 'diff-comments-toggle') return foldComments(at.getAttribute('aria-checked') !== 'true');
    if (at.matches('#diff-files-outline [role=tab]')) return selectTab(at);
    if (at.dataset.threadStep) return step(+at.dataset.threadStep);
    if (at.matches('#outline-comments a[href^="#"]')) {
      e.preventDefault();
      jump(el(at.hash.slice(1)));
      if (narrow.matches) view.setPanelOpen(false);
    }
  });

  document.addEventListener('keydown', function (e) {
    var tab = e.target.closest('#diff-files-outline [role=tab]');
    if (!tab || (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight')) return;
    var other = all('#diff-files-outline [role=tab]').find(function (t) { return t !== tab; });
    selectTab(other);
    other.focus();
  });

  document.addEventListener('change', function (e) {
    if (e.target.id === 'diff-range-from') return limitRange();
    if (!e.target.matches('.diff-viewed-box') || !root()) return;
    e.target.closest('.diff-file').querySelector(e.target.checked ? '.diff-viewed-put' : '.diff-viewed-delete').click();
  });
  document.addEventListener('viewed-failed', function (e) { view.setViewState(e.target, e.target.dataset.viewBefore); });
  document.addEventListener('htmx:after:swap', syncThreads);

  function on(name, run) { document.addEventListener('diff-view:' + name, function (e) { if (root()) run(e); }); }
  on('show-all', function () { setOnly(false); });
  on('folder', folderBadges);
  on('before-single', function () {
    var card = root().querySelector('[data-float]');
    if (card) view.setActive(card.closest('.diff-file'));
  });
  on('arrive', function (e) {
    var target = e.detail, detached = target.closest('#diff-detached');
    if (detached) {
      if (onlySince()) setOnly(false);
      view.setActive(view.files()[0]);
    }
    if (target.matches('tr[data-thread]') && (detached || target.closest('.diff-file'))) {
      e.preventDefault();
      stepAt = target.id;
      showStep();
    } else if (detached) target.scrollIntoView();
  });
  on('start', start);

  function start() {
    view = window.czDiffView;
    limitRange();
    var folded = null;
    try { folded = localStorage.getItem('cz:pr-files:fold'); } catch (e) {}
    el('diff-comments-toggle').setAttribute('aria-checked', folded === 'on');
    syncThreads();
    if (onlySince()) setOnly(true);
  }

  // htmx runs swapped scripts in no set order, so the shared script may have started already.
  if (window.czDiffView && root()) {
    start();
    view.followHash();
  }
})();
