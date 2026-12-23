/* Extra unresolved conversations for pr_files.html, `#unresolved=N` in all (1 to 5, 2 by default). It runs before
   markdown-editor.js, which fills in the reply box of each copy, and before the page's own script, which gives a
   conversation its line from the row above it. */
(function () {
  var EXTRA = [
    ['diff-3', 48, 'internal/store/token_store.go', 'If a scope fails here, the token row is already saved. Could both inserts share a transaction?'],
    ['diff-2', 76, 'internal/middleware/auth.go', 'Worth a test for a token that has no scopes at all.'],
    ['diff-2', 81, 'internal/middleware/auth.go', 'Can the message name the missing scope? A caller can’t tell which one to ask for.'],
    ['diff-0', 127, 'docs/api-reference.md', 'Does this one also allow deleting a branch?'],
  ];
  var asked = parseInt(new URLSearchParams(location.hash.slice(1)).get('unresolved'), 10);
  var total = asked >= 1 && asked <= EXTRA.length + 1 ? asked : 2;
  window.czUnresolvedMock = String(total);
  EXTRA.slice(0, total - 1).forEach(function (t, i) {
    var tr = document.getElementById('thread-2').cloneNode(true);
    tr.id = 'thread-' + (4 + i);
    tr.dataset.resolved = 'false';
    tr.querySelector('[data-resolved-line]').hidden = true;
    tr.querySelector('[data-card]').hidden = false;
    tr.querySelector('[data-resolve-label]').textContent = 'Resolve conversation';
    tr.querySelector('[data-count]').textContent = 1;
    var place = tr.querySelector('[data-thread-place] > span');
    place.replaceChildren.apply(place, (t[2] + ':' + t[1]).match(/[^/]+\/?/g).map(function (part) {
      var span = document.createElement('span');
      span.textContent = part;
      return span;
    }));
    var comments = tr.querySelectorAll('[data-card] > div:has(.prose)');
    comments[0].querySelector('.prose p').textContent = t[3];
    comments[1].remove();
    Array.from(document.querySelectorAll('#' + t[0] + ' .diff-unified tr.diff-line')).find(function (row) {
      return row.cells[1].textContent.trim() === String(t[1]);
    }).after(tr);
  });
})();
