(function () {
  var params = new URLSearchParams(location.hash.slice(1));
  var every = params.get('since') === 'all';
  var ranged = params.has('from') || params.has('to');
  var asks = !ranged && (params.get('review') || 'changed') === 'changed' && (params.get('viewer') || 'reviewer') === 'reviewer' && params.get('merged') !== 'unavailable';
  var show = asks && ['changed', 'files'].indexOf(params.get('show')) >= 0 ? params.get('show') : 'all';
  var narrow = show === 'changed';

  var TOKEN = [
    [' ', 44, 44, '\t}'],
    [' ', 45, 45, '\tfor _, scope := range t.Scopes {'],
    [' ', 46, 46, '\t\tif _, err := s.db.ExecContext(ctx, `INSERT INTO access_token_scopes (access_token_id, scope)'],
    ['-', 47, 0, '\t\t\tVALUES ($1, $2) ON CONFLICT DO NOTHING`, t.ID, scope); err != nil {'],
    ['-', 48, 0, '\t\t\tslog.Warn("scope not saved", "error", err)'],
    ['+', 0, 47, '\t\t\tVALUES ($1, $2)`, t.ID, scope); err != nil {'],
    ['+', 0, 48, '\t\t\treturn err'],
    [' ', 49, 49, '\t\t}'],
    [' ', 50, 50, '\t}'],
    [' ', 51, 51, '\treturn nil'],
  ];
  var CONFIG = [
    [' ', 61, 61, 'type AuthConfig struct {'],
    [' ', 62, 62, '\tCookieName string `mapstructure:"cookie_name"`'],
    ['-', 63, 0, '\tDefaultScopes []string `mapstructure:"default_scopes"`'],
    [' ', 64, 63, '\tSessionTTL time.Duration `mapstructure:"session_ttl"`'],
    [' ', 65, 64, '}'],
  ];

  var NUM = 'w-12 text-right pr-2 text-muted-foreground select-none border-r border-border py-0.5 align-top';
  var FILL = { '+': ' bg-diff-add', '-': ' bg-diff-del', ' ': '' };
  var INK = { '+': ' text-success', '-': ' text-destructive', ' ': ' text-foreground/85' };
  function esc(s) { return s.replace(/&/g, '&amp;').replace(/</g, '&lt;'); }
  function unified(lines, comments) {
    return lines.map(function (l) {
      var plus = comments && l[2] ? '<button type="button" data-comment class="line-comment-button" aria-label="Comment on line ' + l[2] + '">+</button>' : '';
      return '<tr class="group diff-line' + FILL[l[0]] + '"><td tabindex="-1" class="relative min-w-12 ' + NUM + ' focus:outline-none max-sm:w-0 max-sm:min-w-0 max-sm:p-0 max-sm:border-r-0">' + plus + '<span class="max-sm:hidden">' + (l[1] || '') + '</span></td>' +
        '<td class="min-w-12 ' + NUM + '">' + (l[2] || '') + '</td><td class="diff-code pl-3 pr-4 py-0.5 whitespace-pre' + INK[l[0]] + '">' + l[0] + esc(l[3]) + '</td></tr>';
    }).join('');
  }
  function split(lines) {
    var rows = [], dels = [], adds = [];
    function flush() {
      for (var i = 0; i < Math.max(dels.length, adds.length); i++) rows.push([dels[i], adds[i]]);
      dels = []; adds = [];
    }
    lines.forEach(function (l) {
      if (l[0] === '-') dels.push(l); else if (l[0] === '+') adds.push(l); else { flush(); rows.push([l, l]); }
    });
    flush();
    function cell(l, right) {
      var edge = right ? ' border-l border-border' : '';
      if (!l) return '<td class="w-12 bg-muted/30 border-r border-border"></td><td class="px-3 py-0.5 bg-muted/30' + edge + '"></td>';
      return '<td class="' + NUM + '">' + (right ? l[2] : l[1]) + '</td><td class="diff-code pl-3 pr-4 py-0.5 whitespace-pre overflow-hidden' + edge + FILL[l[0]] + INK[l[0]] + '">' + l[0] + esc(l[3]) + '</td>';
    }
    return rows.map(function (r) { return '<tr>' + cell(r[0], false) + cell(r[1], true) + '</tr>'; }).join('');
  }
  function draw(section, lines, header, comments) {
    function gap(layout, from, to, head) { return '<tr data-expander data-layout="' + layout + '" data-from="' + from + '" data-to="' + to + '" data-delta="' + (from > 1 ? lines[lines.length - 1][2] - lines[lines.length - 1][1] : 0) + '" data-header="' + head + '"></tr>'; }
    ['unified', 'split'].forEach(function (layout) {
      var body = section.querySelector('.diff-' + layout + ' tbody');
      var kept = Array.from(body.querySelectorAll('tr[data-thread]'));
      var at = kept.map(function (tr) { return tr.previousElementSibling.cells[1].textContent.trim(); });
      body.innerHTML = gap(layout, 1, lines[0][2] - 1, header) + (layout === 'split' ? split(lines) : unified(lines, comments)) +
        gap(layout, lines[lines.length - 1][2] + 1, 88, '');
      kept.forEach(function (tr, i) {
        var row = Array.from(body.querySelectorAll('.diff-line')).find(function (r) { return r.cells[1].textContent.trim() === at[i]; });
        if (row) row.after(tr);
      });
    });
    section.dataset.rightOnly = '';
    if (window.czDiffWrap) window.czDiffWrap();
  }
  function note(section, html) {
    section.querySelector('.diff-file-body').insertAdjacentHTML('afterbegin', '<p data-since-note class="border-b border-border bg-muted/40 px-4 py-2 text-[12.5px] text-muted-foreground last:border-b-0">' + html + '</p>');
  }
  function counts(section, add, del) {
    section.querySelector('.diff-file-header .ml-auto').innerHTML = (add ? '<span class="text-success">+' + add + '</span>' : '') + (del ? ' <span class="text-destructive ml-1">−' + del + '</span>' : '');
  }
  var WHOLE = '<a href="#" data-show="files" class="font-medium text-foreground underline underline-offset-2 decoration-muted-foreground/50 hover:decoration-foreground">Show the whole file</a>';
  var BASE = '<span class="font-mono">main</span>';

  function addGone(text) {
    var token = document.getElementById('diff-3');
    var gone = token.cloneNode(true);
    gone.id = 'diff-4';
    gone.dataset.viewState = 'unmarked';
    gone.querySelector('bdi').textContent = 'internal/config/config.go';
    gone.querySelector('.diff-changed-pill').outerHTML = '<span class="shrink-0 inline-flex items-center h-[22px] px-2 rounded-full border border-border bg-muted text-xs font-medium text-muted-foreground">No longer changed</span><span class="diff-changed-pill hidden"></span>';
    gone.querySelector('.diff-viewed-box').closest('label').hidden = true;
    gone.querySelector('.diff-viewed-box').closest('label').classList.add('hidden');
    gone.querySelectorAll('[data-since-note]').forEach(function (n) { n.remove(); });
    gone.querySelectorAll('tr[data-thread]').forEach(function (tr) { tr.remove(); });
    draw(gone, CONFIG, '@@ -61,5 +61,4 @@', false);
    note(gone, text);
    counts(gone, 0, 1);
    token.after(gone);
    window.czSince.gone = { path: 'internal/config/config.go', kind: 'U', add: 0, del: 1, since: true };
  }

  window.czSince = {
    show: show, every: every, files: {}, note: note, addGone: addGone,
    drawLatest: function (section) {
      draw(section, TOKEN, '@@ -44,8 +44,8 @@ func (s *TokenStore) Create(ctx context.Context, t model.AccessToken) error {', true);
      counts(section, 2, 2);
    },
  };
  if (every) window.czSince.files = { 'docs/api-reference.md': [0, 0], 'internal/middleware/auth.go': [14, 5] };
  window.czSince.files['internal/store/token_store.go'] = [2, 2];

  if (narrow) {
    var token = document.getElementById('diff-3');
    draw(token, TOKEN, '@@ -44,8 +44,8 @@ func (s *TokenStore) Create(ctx context.Context, t model.AccessToken) error {', true);
    counts(token, 2, 2);
    if (every) {
      note(token, BASE + ' also changed this file. Its changes are left out.');
      var docs = document.getElementById('diff-0');
      docs.querySelectorAll('.diff-file-body > *').forEach(function (part) { part.style.display = 'none'; part.dataset.off = ''; });
      counts(docs, 0, 0);
      note(docs, 'Only ' + BASE + ' changed this file since your review. 2 conversations are on lines not shown here. ' + WHOLE);
      note(document.getElementById('diff-2'), 'The pull request and ' + BASE + ' changed the same lines, so this is the whole diff.');
      addGone('This file is no longer in the pull request. These are the changes that were undone.');
    }
  }

  document.getElementById('diff-since-gone').hidden = !(every && show === 'files');

  document.addEventListener('click', function (e) {
    var a = e.target.closest('[data-show]');
    if (!a || a.closest('tr[data-thread]')) return;
    e.preventDefault();
    var p = new URLSearchParams(location.hash.slice(1));
    if (a.dataset.show === 'all') p.delete('show'); else p.set('show', a.dataset.show);
    location.hash = p.toString();
    location.reload();
  });
})();
