// The commit page's diff controls (fragments.CommitFileDiff, pages.Commit): Collapse all / Expand all, and opening a
// collapsed file that a #diff-N link jumps to. Each file collapses as a native <details> without this script.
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
