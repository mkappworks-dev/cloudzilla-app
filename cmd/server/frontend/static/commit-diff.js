// The commit page's diff controls (fragments.CommitFileDiff, pages.Commit): Collapse all / Expand all, the Unified |
// Split layout (remembered in localStorage cz:diff-view, which the PR Files tab shares), Viewed ticks (localStorage
// cz:commit-viewed:<sha>), and opening a collapsed file that a #diff-N link jumps to. Each file collapses as a native <details> without this script.
(function () {
  var files = Array.prototype.slice.call(document.querySelectorAll('#diff-root details.diff-file'));
  if (!files.length) return;
  document.querySelector('[data-diff-tools]').hidden = false;

  var allBtn = document.getElementById('diff-collapse-all');
  function anyOpen() {
    return files.some(function (f) {
      return f.open;
    });
  }
  function syncAll() {
    allBtn.querySelector('span').textContent = anyOpen() ? 'Collapse all' : 'Expand all';
  }
  allBtn.addEventListener('click', function () {
    var open = !anyOpen();
    files.forEach(function (f) {
      f.open = open;
    });
    // toggle events fire a task later, so the label would lag a click.
    syncAll();
  });
  files.forEach(function (f) {
    f.addEventListener('toggle', syncAll);
  });
  syncAll();

  var root = document.getElementById('diff-root');
  var viewBtns = Array.prototype.slice.call(document.querySelectorAll('#diff-view-unified, #diff-view-split'));
  function setView(view) {
    root.dataset.view = view;
    viewBtns.forEach(function (b) {
      var on = b.dataset.view === view;
      b.setAttribute('aria-pressed', on);
      b.classList.toggle('bg-muted', on);
      b.classList.toggle('text-muted-foreground', !on);
    });
  }
  viewBtns.forEach(function (b) {
    b.addEventListener('click', function () {
      setView(b.dataset.view);
      try {
        localStorage.setItem('cz:diff-view', b.dataset.view);
      } catch (e) {}
    });
  });
  setView(root.dataset.view);

  // A commit never changes, so a tick never goes stale and stays in this browser; no server state to keep.
  var viewedKey = 'cz:commit-viewed:' + root.dataset.commit;
  var viewed = {};
  try {
    (JSON.parse(localStorage.getItem(viewedKey)) || []).forEach(function (p) {
      viewed[p] = true;
    });
  } catch (e) {}
  var count = document.getElementById('diff-viewed-count');
  function pathOf(f) {
    return f.querySelector('.diff-file-path').title;
  }
  function paintViewed(f) {
    var on = !!viewed[pathOf(f)];
    f.querySelector('.diff-viewed-box').checked = on;
    var path = f.querySelector('.diff-file-path');
    path.classList.toggle('text-muted-foreground', on);
    path.classList.toggle('text-foreground', !on);
    var entry = document.querySelector('nav[aria-label="Changed files"] a[href="#' + f.id + '"]');
    if (entry) entry.classList.toggle('opacity-60', on);
  }
  function paintCount() {
    var n = files.filter(function (f) {
      return viewed[pathOf(f)];
    }).length;
    count.textContent = n + ' / ' + files.length + ' viewed';
  }
  files.forEach(function (f) {
    var box = f.querySelector('.diff-viewed-box');
    f.querySelector('[data-viewed]').hidden = false;
    box.addEventListener('change', function () {
      var p = pathOf(f);
      if (box.checked) viewed[p] = true;
      else delete viewed[p];
      paintViewed(f);
      paintCount();
      if (box.checked) {
        f.open = false;
        syncAll();
      }
      try {
        localStorage.setItem(viewedKey, JSON.stringify(Object.keys(viewed)));
      } catch (e) {}
    });
    if (viewed[pathOf(f)]) f.open = false;
    paintViewed(f);
  });
  paintCount();
  syncAll();

  function reveal(id) {
    var f = id && document.getElementById(id);
    if (f && f.matches('details.diff-file') && !f.open) {
      f.open = true;
      f.scrollIntoView();
    }
  }
  function revealHash() {
    try {
      reveal(decodeURIComponent(location.hash.slice(1)));
    } catch (e) {}
  }
  // A click on a link to the hash already in the URL fires no hashchange, so links open their file themselves.
  document.addEventListener('click', function (e) {
    var a = e.target.closest && e.target.closest('a[href^="#diff-"]');
    if (a) reveal(a.getAttribute('href').slice(1));
  });
  window.addEventListener('hashchange', revealHash);
  revealHash();
})();
