// The controls of a diff of many files. A pull request adds its own in pull-files.js, which hears of what happens here
// through "diff-view:" events.
(function () {
  if (window.czDiffView) { window.czDiffView.start(); return; }
  var narrow = matchMedia('(width < 64rem)');
  var spy = null;

  function el(id) { return document.getElementById(id); }
  function root() { return el('diff-files-outline') && el('diff-root'); }
  function all(selector, scope) { return Array.from((scope || root()).querySelectorAll(selector)); }
  function store(key, value) { try { localStorage.setItem(key, value); } catch (e) {} }
  function load(key) { try { return localStorage.getItem(key); } catch (e) { return null; } }
  function tell(name, detail) { return document.dispatchEvent(new CustomEvent('diff-view:' + name, { cancelable: true, detail: detail })); }

  function files() { return all('.diff-file'); }
  function active() { return root().querySelector('.diff-file[data-active]'); }
  function single() { return 'single' in root().dataset; }
  function onlySince() { return 'only' in root().dataset; }
  function shown() { return onlySince() ? files().filter(function (s) { return 'since' in s.dataset; }) : files(); }
  function rowsOf(section) { return all('#outline-files a[href="#' + section.id + '"]'); }

  function isCollapsed(section) { return section.querySelector('.diff-file-body').classList.contains('hidden'); }
  function fold(section, collapsed) {
    section.querySelector('.diff-file-body').classList.toggle('hidden', collapsed);
    section.querySelector('.diff-file-caret').style.transform = collapsed ? 'rotate(-90deg)' : '';
    section.querySelector('.diff-file-toggle').setAttribute('aria-expanded', !collapsed);
  }
  function setCollapsed(section, collapsed) {
    fold(section, collapsed);
    nameCollapseAll();
  }
  function nameCollapseAll() {
    el('diff-collapse-all').querySelector('span').textContent = files().every(isCollapsed) ? 'Expand all' : 'Collapse all';
  }

  function setActive(section) {
    files().forEach(function (s) { s.toggleAttribute('data-active', s === section); });
    all('#outline-files [data-path] a').forEach(function (a) {
      if (a.hash === '#' + section.id) a.setAttribute('aria-current', 'true');
      else a.removeAttribute('aria-current');
    });
    if (single() && section.dataset.viewState !== 'viewed') setCollapsed(section, false);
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
    var detached = el('diff-detached');
    if (detached) detached.hidden = single() && at > 0;
  }

  function toTop() {
    if (root().getBoundingClientRect().top < 0) root().scrollIntoView();
  }

  function reveal(section) {
    if (shown().indexOf(section) < 0) tell('show-all');
    if (section !== active()) setActive(section);
    if (isCollapsed(section)) setCollapsed(section, false);
  }

  function followHash() {
    if (!root() || location.hash.length < 2) return;
    var target = el(location.hash.slice(1));
    if (!target) try { target = el(decodeURIComponent(location.hash.slice(1))); } catch (e) {}
    if (!target) return;
    var section = target.closest('.diff-file');
    if (section) reveal(section);
    if (tell('arrive', target) && section) target.scrollIntoView();
  }

  function watchScroll() {
    if (spy) spy.disconnect();
    spy = new IntersectionObserver(function (entries) {
      if (!root() || single()) return;
      entries.forEach(function (e) { if (e.isIntersecting) setActive(e.target); });
    }, { rootMargin: '-8% 0px -82% 0px' });
    files().forEach(function (s) { spy.observe(s); });
  }

  function paintView(section, state) {
    section.dataset.viewState = state;
    section.querySelector('.diff-viewed-box').checked = state === 'viewed';
    var pill = section.querySelector('.diff-changed-pill');
    pill.classList.toggle('hidden', state !== 'changed');
    pill.classList.toggle('inline-flex', state === 'changed');
    section.querySelector('.diff-file-toggle > span').classList.toggle('text-muted-foreground', state === 'viewed');
    rowsOf(section).forEach(function (a) { a.dataset.view = state; });
    fold(section, state === 'viewed');
  }
  function setViewState(section, state) {
    paintView(section, state);
    nameCollapseAll();
    countViewed();
  }
  function countViewed() {
    var total = all('.diff-viewed-box').length, done = all('.diff-viewed-box:checked').length;
    el('diff-viewed-count').textContent = done + ' of ' + total + ' viewed';
    el('diff-viewed-bar').style.width = (total ? Math.floor(done * 100 / total) : 0) + '%';
    el('diff-viewed-bar').parentNode.setAttribute('aria-valuenow', done);
  }

  // What a commit or a comparison has ticked stays in this browser. A commit never changes, so its marks are paths. A
  // comparison's are the two blobs of each path, which a later push may change.
  var COMPARISONS = 'cz:compare-viewed', KEPT = 50;
  function inBrowser() { return 'marks' in root().dataset; }
  function commitKey() { return root().dataset.marks === 'commit' && 'cz:commit-viewed:' + root().dataset.marksName; }
  function read(key, empty) { try { return JSON.parse(localStorage.getItem(key)) || empty; } catch (e) { return empty; } }

  function marks() {
    if (!commitKey()) return new Map((read(COMPARISONS, []).find(function (c) { return c.name === root().dataset.marksName; }) || { files: [] }).files);
    return new Map(read(commitKey(), []).map(function (path) { return [path, null]; }));
  }
  function keep(ticked) {
    if (commitKey()) return store(commitKey(), JSON.stringify(Array.from(ticked.keys())));
    var name = root().dataset.marksName;
    var list = read(COMPARISONS, []).filter(function (c) { return c.name !== name; });
    if (ticked.size) list.unshift({ name: name, files: Array.from(ticked) });
    store(COMPARISONS, JSON.stringify(list.slice(0, KEPT)));
  }
  function paintMarks() {
    var ticked = marks();
    files().forEach(function (section) {
      if (!ticked.has(section.dataset.mark) || !section.querySelector('.diff-viewed-box')) return;
      var blobs = ticked.get(section.dataset.mark), changed = blobs && blobs !== section.dataset.blobs, folded = isCollapsed(section);
      paintView(section, changed ? 'changed' : 'viewed');
      if (changed) fold(section, folded);
    });
    countViewed();
    if (ticked.size) keep(ticked);
  }

  document.addEventListener('change', function (e) {
    if (!e.target.matches('.diff-viewed-box') || !root()) return;
    var section = e.target.closest('.diff-file'), viewed = e.target.checked;
    section.dataset.viewBefore = section.dataset.viewState;
    setViewState(section, viewed ? 'viewed' : '');
    if (!inBrowser()) return;
    var ticked = marks();
    if (viewed) ticked.set(section.dataset.mark, section.dataset.blobs); else ticked.delete(section.dataset.mark);
    keep(ticked);
  });

  function stateOf(id) { return el(id).hasAttribute('aria-checked') ? 'aria-checked' : 'aria-pressed'; }
  function press(id, on) { el(id).setAttribute(stateOf(id), on); }
  function pressed(id) { return el(id).getAttribute(stateOf(id)) === 'true'; }

  function setView(view) {
    root().dataset.view = view;
    press('diff-view-unified', view === 'unified');
    press('diff-view-split', view === 'split');
  }
  function setSingle(on) {
    root().toggleAttribute('data-single', on);
    press('diff-single-file', on);
    setActive(active());
  }
  function setWrap(on) {
    root().classList.toggle('wrap-lines', on);
    if (window.czDiffWrap) window.czDiffWrap();
    press('diff-wrap-toggle', on);
  }
  function setWide(on) {
    document.documentElement.toggleAttribute('data-wide', on);
    press('diff-wide-toggle', on);
  }
  function setFileLayout(tree) {
    el('diff-files-list').classList.toggle('hidden', tree);
    el('diff-files-tree').classList.toggle('hidden', !tree);
    press('diff-files-list-btn', !tree);
    press('diff-files-tree-btn', tree);
  }

  function singleKey() { return inBrowser() ? 'cz:diff-files:single' : 'cz:pr-files:single'; }

  var toggles = {
    'diff-view-unified': function () { store('cz:diff-view', 'unified'); setView('unified'); },
    'diff-view-split': function () { store('cz:diff-view', 'split'); setView('split'); },
    'diff-ws-toggle': function (on) { root().classList.toggle('hide-ws', on); press('diff-ws-toggle', on); },
    'diff-wrap-toggle': function (on) { store('cz:pr-files:wrap', on ? 'on' : 'off'); setWrap(on); },
    'diff-wide-toggle': function (on) { store('cz:pr-files:wide', on ? 'on' : 'off'); setWide(on); },
    'diff-collapse-all': function () {
      var collapse = !files().every(isCollapsed);
      files().forEach(function (s) { fold(s, collapse); });
      nameCollapseAll();
    },
    'diff-single-file': function (on) {
      store(singleKey(), on ? 'on' : 'off');
      if (on) tell('before-single');
      var section = active();
      setSingle(on);
      if (on) toTop(); else section.scrollIntoView();
    },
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

  function filterFiles() {
    var q = el('diff-files-search').value.trim().toLowerCase(), left = 0;
    all('#outline-files li[data-path]').forEach(function (li) {
      li.hidden = (onlySince() && !('since' in li.dataset)) || li.dataset.path.toLowerCase().indexOf(q) < 0;
      if (!li.hidden) left++;
    });
    all('#diff-files-tree li[data-folder]').forEach(function (li) { li.hidden = !li.querySelector('li[data-path]:not([hidden])'); });
    el('diff-files-none').textContent = left ? '' : 'No files match.';
  }

  document.addEventListener('click', function (e) {
    if (!root()) return;
    var at = e.target.closest('#diff-root button, #diff-root a, #diff-root .diff-file-header');
    if (!at) return;
    if (toggles[at.id]) return toggles[at.id](!pressed(at.id));
    if (at.id === 'diff-files-toggle' || at.id === 'diff-files-phone-toggle') return setPanelOpen(!panelOpen());
    if (at.matches('.diff-tree-folder')) {
      var folded = at.getAttribute('aria-expanded') === 'true';
      at.setAttribute('aria-expanded', !folded);
      at.nextElementSibling.classList.toggle('hidden', folded);
      return tell('folder');
    }
    if (at.dataset.fileStep) {
      var list = shown();
      setActive(list[list.indexOf(active()) + +at.dataset.fileStep]);
      return toTop();
    }
    if (at.matches('.diff-file-toggle, .diff-file-header')) {
      if (e.target.closest('label')) return;
      var section = at.closest('.diff-file');
      return setCollapsed(section, !isCollapsed(section));
    }
    if (at.matches('#outline-files a[href^="#"]')) {
      if (single()) e.preventDefault();
      reveal(el(at.hash.slice(1)));
      if (single()) toTop();
      if (narrow.matches) setPanelOpen(false);
    }
  });

  document.addEventListener('input', function (e) { if (e.target.id === 'diff-files-search') filterFiles(); });
  addEventListener('hashchange', followHash);

  function start() {
    if (!root()) return;
    setView(root().dataset.view);
    setSingle(single());
    var wrap = load('cz:pr-files:wrap');
    setWrap(wrap ? wrap === 'on' : matchMedia('(width < 40rem)').matches);
    setWide('wide' in document.documentElement.dataset);
    setFileLayout(load('cz:pr-files:layout') === 'tree');
    setActive(active());
    if (inBrowser()) paintMarks();
    nameCollapseAll();
    tell('start');
    followHash();
    watchScroll();
  }

  window.czDiffView = {
    start: start, reveal: reveal, followHash: followHash, shown: shown, active: active, setActive: setActive, showNav: showNav,
    filterFiles: filterFiles, setViewState: setViewState, setPanelOpen: setPanelOpen, panelOpen: panelOpen, files: files, rowsOf: rowsOf,
  };
  start();
})();
