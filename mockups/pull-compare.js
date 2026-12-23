(function () {
  var BASE = 'daisy/scopes-table';
  var DOCS = 'docs/api-reference.md', SQL = 'internal/db/migrations/0042_access_token_scopes.sql', AUTH = 'internal/middleware/auth.go', TOKEN = 'internal/store/token_store.go';
  var COMMITS = [
    { sha: '5d2e8c1', title: 'feat(auth): add access_token_scopes and RequireScope middleware', when: 'May 12' },
    { sha: '3b1f7da', title: 'docs(api): describe token scopes', when: 'May 13' },
    { sha: '9c8e2a4', title: 'fix(tokens): return an error when a scope can’t be saved', when: 'May 13' },
  ];
  var LAST = COMMITS.length - 1;
  var params = new URLSearchParams(location.hash.slice(1));
  function at(sha) { return COMMITS.findIndex(function (c) { return c.sha === sha; }); }
  var from = params.has('from') ? at(params.get('from')) : -1;
  var to = params.has('to') ? at(params.get('to')) : LAST;
  var gone = (params.has('from') && from < 0) || (params.has('to') && to < 0);
  if (gone || from >= to) { from = -1; to = LAST; }
  var partial = from >= 0 || to < LAST, old = to < LAST;
  function has(i) { return i > from && i <= to; }

  var files = null;
  if (partial) {
    files = {};
    if (has(1)) files[DOCS] = [9, 0];
    if (has(0)) { files[SQL] = [12, 0]; files[AUTH] = [14, 5]; }
    if (has(0)) files[TOKEN] = [6, 0]; else if (has(2)) files[TOKEN] = [2, 2];
  }
  window.czCompare = { files: files, old: old };

  function el(id) { return document.getElementById(id); }
  function sha(i) { return '<span class="font-mono text-foreground">' + COMMITS[i].sha + '</span>'; }
  function plural(n, one, many) { return n + ' ' + (n === 1 ? one : many); }
  function isThread(tr) { return tr.matches('tr:has(> td [data-card])'); }

  if (partial) {
    document.querySelectorAll('.diff-file').forEach(function (section) {
      if (section.querySelector('bdi').textContent in files && !old) return;
      Array.from(section.querySelectorAll('tr')).filter(isThread).forEach(function (tr) {
        tr.dataset.off = '';
        tr.style.display = 'none';
      });
    });
    var token = el('diff-3');
    if (has(2) && !has(0)) czSince.drawLatest(token);
    else if (!has(2)) token.querySelectorAll('.diff-code').forEach(function (td) {
      if (/^\+\t+VALUES/.test(td.textContent)) td.textContent = td.textContent.replace('`, t.ID', ' ON CONFLICT DO NOTHING`, t.ID');
      else if (/^\+\t+return err$/.test(td.textContent)) td.textContent = '+\t\t\tslog.Warn("scope not saved", "error", err)';
    });
    if (czSince.every && !old && files[TOKEN]) {
      czSince.note(token, '<span class="font-mono">main</span> also changed this file. Its changes are left out.');
      if (from >= 0) czSince.addGone('This file is no longer in the pull request. These are the changes that these commits undid.');
    }
    if (old) document.querySelectorAll('.diff-file').forEach(function (section) {
      section.dataset.viewState = 'unmarked';
      section.querySelector('.diff-file-body').classList.remove('hidden');
      section.querySelector('.diff-file-caret').style.transform = '';
      section.querySelector('.diff-file-toggle').setAttribute('aria-expanded', 'true');
      section.querySelector('.diff-changed-pill').classList.replace('inline-flex', 'hidden');
      section.querySelector('.diff-viewed-box').closest('label').hidden = true;
      section.querySelectorAll('[data-comment]').forEach(function (b) { b.classList.add('hidden!'); b.disabled = true; });
    });
  }

  var show = czSince.show !== 'all';
  var only = partial && to - from === 1;
  el('compare-label').innerHTML = show ? 'Since your review' : !partial ? 'All changes'
    : only ? 'Only ' + sha(to) : from < 0 ? 'Up to ' + sha(to) : sha(from) + ' → ' + sha(to);

  var text = '';
  if (gone) text = 'That commit is no longer in this pull request: the branch was rewritten since the link was made. These are all the changes.';
  else if (only) text = 'Only what ' + sha(to) + ' changed.';
  else if (partial && from < 0) text = 'The pull request as it was at ' + sha(to) + ', without the ' + plural(LAST - to, 'commit', 'commits') + ' after it.';
  else if (partial) text = 'What changed after ' + sha(from) + ', up to and including ' + sha(to) + '.';
  if (old) text += ' Comments and Viewed marks belong to the latest version, so they are off here.';
  if (text) {
    el('compare-strip').hidden = false;
    el('compare-strip-text').innerHTML = text;
    el('compare-strip').querySelector('a').hidden = gone;
  }

  var CHECK = '<svg class="shrink-0 invisible group-aria-[current=true]/pick:visible" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><polyline points="20 6 9 17 4 12"></polyline></svg>';
  function current(on) { return on ? ' aria-current="true"' : ''; }
  el('compare-commits').innerHTML = COMMITS.map(function (c, i) {
    var upto = partial && from < 0 && to === i && !(only && params.get('only'));
    var alone = only && to === i && !upto;
    return '<li class="flex items-center gap-1 rounded-xs pr-1 hover:bg-accent has-[[aria-current=true]]:bg-accent">' +
      '<a href="#to=' + c.sha + '" data-compare="' + (i === LAST ? '' : 'to=' + c.sha) + '"' + current(upto) + ' title="' + c.title + '" class="group/pick flex min-w-0 flex-1 items-center gap-2 rounded-xs px-2 py-1.5 focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring">' + CHECK +
      '<span class="min-w-0 flex-1"><span class="block truncate text-[13px]">' + c.title + '</span><span class="block text-xs text-muted-foreground"><span class="font-mono">' + c.sha + '</span> · ' + c.when + (i === LAST ? ' · latest' : '') + '</span></span></a>' +
      '<a href="#from=' + (i ? COMMITS[i - 1].sha : '') + '&to=' + c.sha + '" data-compare="' + (i ? 'from=' + COMMITS[i - 1].sha + '&' : 'only=1&') + 'to=' + c.sha + '"' + current(alone) + ' aria-label="Only what ' + c.sha + ' changed" class="shrink-0 rounded-sm border border-input bg-card px-2 py-1 text-xs text-muted-foreground hover:border-border-strong hover:text-foreground focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring aria-[current=true]:border-foreground aria-[current=true]:font-medium aria-[current=true]:text-foreground">Only this</a></li>';
  }).reverse().join('');
  el('compare-all').toggleAttribute('data-on', !partial && !show);
  [['compare-all', !partial && !show], ['compare-since', show]].forEach(function (p) { if (p[1]) el(p[0]).setAttribute('aria-current', 'true'); });

  var start = el('compare-from'), end = el('compare-to');
  start.innerHTML = '<option value="">' + BASE + '</option>' + COMMITS.slice(0, LAST).map(function (c) { return '<option value="' + c.sha + '">' + c.sha + ' ' + c.title + '</option>'; }).join('');
  end.innerHTML = COMMITS.map(function (c) { return '<option value="' + c.sha + '">' + c.sha + ' ' + c.title + '</option>'; }).join('');
  start.value = from < 0 ? '' : COMMITS[from].sha;
  end.value = COMMITS[to].sha;
  function order() {
    Array.from(end.options).forEach(function (o, i) { o.disabled = i <= at(start.value); });
    if (end.selectedOptions[0].disabled) end.value = COMMITS[LAST].sha;
  }
  start.addEventListener('change', order);
  order();

  function go(set) {
    var p = new URLSearchParams(location.hash.slice(1));
    ['from', 'to', 'only', 'show'].forEach(function (k) { p.delete(k); });
    new URLSearchParams(set).forEach(function (v, k) { p.set(k, v); });
    location.hash = p.toString();
    location.reload();
  }
  document.addEventListener('click', function (e) {
    var a = e.target.closest('[data-compare]');
    if (!a) return;
    e.preventDefault();
    go(a.dataset.compare);
  });
  el('compare-form').addEventListener('submit', function (e) {
    e.preventDefault();
    var a = at(start.value), b = at(end.value);
    if (a < 0 && b === LAST) go('');
    else go((a < 0 ? '' : 'from=' + COMMITS[a].sha + '&') + 'to=' + COMMITS[b].sha);
  });
})();
