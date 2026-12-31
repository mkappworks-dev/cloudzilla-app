(function () {
  var page = location.pathname.split('/').pop().replace('.html', '');
  var diff = page === 'pr_files' || page === 'commit' || page === 'compare';
  var small = matchMedia('(max-width: 1023.98px)');
  var state = new URLSearchParams(location.search).get('symbols');
  var CODE = page === 'pr_files' ? 'td.diff-code' : page === 'commit' ? 'td.diff-text' : page === 'compare' ? 'details td.whitespace-pre' : '.hl td.whitespace-pre';
  var RING = 'focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring';

  var KNOWN = {
    New: { kind: 'function', defs: [['internal/router/router.go', 11, 'func New(h *handler.Handlers) http.Handler {']], refs: [
      ['cmd/server/main.go', [[64, 'srv.Handler = router.New(handlers)']]],
      ['internal/router/router_test.go', [[18, 'h := New(testHandlers(t))'], [41, 'srv := httptest.NewServer(New(testHandlers(t)))'], [77, 'if got := New(nil); got == nil {']]]] },
    PageBlob: { kind: 'method', defs: [['internal/handler/code_page_handler.go', 212, 'func (h *Handler) PageBlob(w http.ResponseWriter, r *http.Request) {']], refs: [
      ['internal/router/router.go', [[20, 'r.Get("/blob/*", h.PageBlob)']]],
      ['internal/handler/code_page_handler_test.go', [[58, 'h.PageBlob(rec, req)'], [96, 'h.PageBlob(rec, reqAt(t, "feature/x"))']]]] },
    Get: { kind: 'method', defs: [
      ['internal/service/pull_service.go', 188, 'func (s *PullService) Get(ctx context.Context, owner, repo string, number int) (*model.PullRequest, error) {'],
      ['internal/service/release_service.go', 71, 'func (s *ReleaseService) Get(ctx context.Context, id int64) (*model.Release, error) {'],
      ['internal/store/milestone_store.go', 44, 'func (s *MilestoneStore) Get(ctx context.Context, id int64) (*model.Milestone, error) {'],
      ['internal/storage/local.go', 63, 'func (b *Local) Get(ctx context.Context, key string) (io.ReadCloser, error) {']], refs: [
      ['internal/router/router.go', [[14, 'r.Get("/", h.Home)'], [15, 'r.Get("/explore", h.Explore)'], [18, 'r.Get("/", h.PageRepo)'], [19, 'r.Get("/tree/*", h.PageTree)']]],
      ['internal/handler/pull_page_handler.go', [[92, 'pull, err := h.Services.Pull.Get(r.Context(), owner, repoName, number)']]]], more: 200 },
    RequireScope: { kind: 'function', defs: [['internal/middleware/auth.go', 76, 'func RequireScope(scope string) func(http.Handler) http.Handler {', 1]], refs: [
      ['internal/router/router.go', [[418, 'r.With(middleware.RequireScope("repo:write")).Post("/pulls", h.CreatePull)'], [427, 'r.With(middleware.RequireScope("repo:read")).Get("/pulls", h.ListPulls)']]],
      ['internal/middleware/auth_test.go', [[133, 'next := RequireScope("repo:write")(ok)']]]] },
    Scopes: { kind: 'field', defs: [['internal/model/access_token.go', 21, 'Scopes []string `db:"-"`']], refs: [
      ['internal/middleware/auth.go', [[80, 'if !slices.Contains(token.Scopes, scope) && !slices.Contains(token.Scopes, "*") {', 1]]],
      ['internal/store/token_store.go', [[66, 'for _, scope := range t.Scopes {', 1]]],
      ['internal/handler/token_handler.go', [[48, 'token.Scopes = r.Form["scope"]']]]] },
    ServeHTTP: { kind: 'method', old: true, defs: [['internal/ssh/bridge.go', 30, 'func (b *bridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {']], refs: [
      ['internal/middleware/auth.go', [[71, 'next.ServeHTTP(w, r)', 1]]],
      ['internal/middleware/csrf.go', [[81, 'next.ServeHTTP(w, r)']]]] },
    GetByOwnerAndName: { kind: 'method', defs: [['internal/store/repo_store.go', 97, 'func (s *RepoStore) GetByOwnerAndName(ctx context.Context, owner, name string) (*model.Repository, error) {']], refs: [
      ['internal/service/repo_service.go', [[18, 'repo, err := s.stores.Repos.GetByOwnerAndName(ctx, owner, name)', 1]]]] }
  };
  var DEFAULT = { blob: 'PageBlob', blame: 'New', commit: 'GetByOwnerAndName', pr_files: 'Scopes', compare: 'Scope' }[page];
  var STATE_NAME = { several: 'Get', large: 'Get', definition: 'New', none: 'NewRouter', find: '' };

  function esc(s) { return String(s).replace(/[&<>"]/g, function (c) { return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]; }); }
  function marked(code, name) {
    return esc(code).replace(new RegExp('(^|[^\\w$])(' + name.replace(/\$/g, '\\$') + ')(?![\\w$])', 'g'), '$1<mark class="rounded-xs bg-primary/20 text-foreground">$2</mark>');
  }
  function pathHTML(p) {
    var i = p.lastIndexOf('/') + 1;
    return '<span class="truncate font-mono text-[12px] [direction:rtl]"><bdi><span class="text-muted-foreground">' + esc(p.slice(0, i)) + '</span><span class="text-foreground">' + esc(p.slice(i)) + '</span></bdi></span>';
  }
  function where(here) {
    if (!diff) return '';
    return here ? '<span class="ml-auto shrink-0 rounded-full border border-border px-1.5 text-xs text-muted-foreground">In this diff</span>'
      : '<svg class="ml-auto shrink-0 text-muted-foreground" width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" role="img" aria-label="Opens in a new tab"><path d="M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 01-1 1H5a1 1 0 01-1-1V7a1 1 0 011-1h5"></path></svg>';
  }
  function href(p, line, here) {
    var row = here && diff && Array.prototype.find.call(document.querySelectorAll('.diff-file, article, details'), function (s) { return s.textContent.indexOf(p) >= 0; });
    if (row && row.id) return '#' + row.id;
    return 'blob.html?path=' + p + '#L' + line;
  }
  function heading(text, count) {
    return '<h3 class="px-4 pt-3 pb-1 text-xs font-medium text-muted-foreground">' + text + (count ? ' <span class="font-mono">' + count + '</span>' : '') + '</h3>';
  }
  function def(d, name) {
    return '<li><a data-row href="' + href(d[0], d[1], d[3]) + '"' + (diff && !d[3] ? ' target="_blank" rel="noopener"' : '') + ' class="block px-4 py-1.5 hover:bg-accent ' + RING + '">' +
      '<span class="flex items-center gap-2 min-w-0">' + pathHTML(d[0]) + '<span class="shrink-0 -ml-2 font-mono text-[12px] text-muted-foreground">:' + d[1] + '</span>' + where(d[3]) + '</span>' +
      '<code class="mt-0.5 block truncate font-mono text-[12px] text-foreground/85">' + marked(d[2], name) + '</code></a></li>';
  }
  function refs(list, name) {
    return list.map(function (f) {
      return '<li class="pt-1 pb-1.5"><div class="flex items-center gap-2 px-4 py-0.5 min-w-0">' + pathHTML(f[0]) + '</div><ul>' + f[1].map(function (l) {
        return '<li><a data-row href="' + href(f[0], l[0], l[2]) + '"' + (diff && !l[2] ? ' target="_blank" rel="noopener"' : '') + ' class="flex items-center gap-3 px-4 py-[3px] max-lg:py-2 hover:bg-accent ' + RING + '">' +
          '<span class="w-9 shrink-0 text-right font-mono text-[12px] text-muted-foreground">' + l[0] + '</span><code class="min-w-0 truncate font-mono text-[12px] text-foreground/85">' + marked(l[1], name) + '</code>' + where(l[2]) + '</a></li>';
      }).join('') + '</ul></li>';
    }).join('');
  }
  var SPIN = '<svg class="shrink-0 animate-spin motion-reduce:animate-none" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" aria-hidden="true"><path d="M21 12a9 9 0 11-6.2-8.6"></path></svg>';
  function note(html, icon) {
    return '<p role="status" class="flex items-start gap-2 border-b border-border bg-muted/40 px-4 py-2 text-[12.5px] text-muted-foreground">' + (icon ? '<span class="mt-[3px]">' + icon + '</span>' : '') + '<span>' + html + '</span></p>';
  }
  function empty(html) { return '<p class="px-4 py-8 text-center text-[12.5px] text-muted-foreground">' + html + '</p>'; }
  var SEARCH = '<a href="code_search.html" class="font-medium text-foreground underline underline-offset-2 decoration-muted-foreground/50 hover:decoration-foreground">Search the default branch</a>';

  var box = document.createElement('dialog');
  box.id = 'symbol-box';
  box.setAttribute('aria-labelledby', 'symbol-box-title');
  box.className = 'fixed inset-auto z-[86] m-0 max-w-none overflow-y-auto overscroll-contain rounded-xl border border-border-strong bg-card p-0 text-foreground shadow-2xl backdrop:bg-black/50 ' +
    'transition duration-150 starting:open:opacity-0 starting:open:-translate-y-1 motion-reduce:transition-none lg:w-[36rem] lg:max-h-[min(30rem,60vh)] ' +
    'max-lg:inset-x-0 max-lg:bottom-0 max-lg:mx-auto max-lg:w-full max-lg:max-w-[40rem] max-lg:max-h-[75dvh] max-lg:rounded-b-none max-lg:border-b-0 max-lg:duration-200 max-lg:starting:open:opacity-100 max-lg:starting:open:translate-y-full';
  document.body.appendChild(box);
  var anchor = null, back = null;

  function top(title, sub) {
    return '<header class="sticky top-0 z-10 flex min-h-11 items-center gap-2 border-b border-border bg-card pl-4 pr-2">' + title +
      (sub ? '<span class="shrink-0 text-[12px] text-muted-foreground">' + sub + '</span>' : '') +
      '<button type="button" data-symbol-close aria-label="Close" class="ml-auto grid size-8 max-lg:size-10 shrink-0 place-items-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring"><svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M18 6L6 18M6 6l12 12"></path></svg></button></header>';
  }
  function show(name, st, old) {
    var s = KNOWN[name] || { kind: '', defs: [], refs: [[currentPath(), [[lineOf(name), 'Every other name in this mock has this one sample use of ' + name + '.']]]] };
    var defs = s.defs, list = s.refs, count = 0, body = '';
    var folder = st === 'large' || st === 'busy' || st === 'own-busy', failed = st === 'error' || st === 'limited', bare = failed || st === 'none' || st === 'loading' || st === 'file-large';
    if (st === 'reading') { defs = []; list = list.slice(0, 1); }
    if (folder) { defs = defs.filter(function (d) { return /^internal\/router\//.test(d[0]); }); list = list.slice(0, 1); }
    list.forEach(function (f) { count += f[1].length; });
    if (old || s.old) body += note('Showing the code before this change, at <span class="font-mono">6b1f2c9</span>.');
    if (st === 'reading') body += note('Reading the rest of the repository… <span class="tabular-nums">1,204 of 2,814</span> files', SPIN);
    if (st === 'large') body += note('This repository is too large to search in full. Showing <span class="font-mono">internal/router</span> only.');
    if (st === 'busy') body += note('The server is reading other repositories. Showing <span class="font-mono">internal/router</span> only. <button type="button" class="font-medium text-foreground underline underline-offset-2">Try again</button>');
    if (st === 'own-busy') body += note('The server is still reading other commits that you opened. Showing <span class="font-mono">internal/router</span> only. <button type="button" class="font-medium text-foreground underline underline-offset-2">Try again</button>');
    if (st === 'loading') body = '<p role="status" class="flex items-center justify-center gap-2 px-4 py-8 text-[12.5px] text-muted-foreground">' + SPIN + 'Looking up…</p>';
    else if (failed) body = '<p role="alert" class="m-4 rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">' + (st === 'limited' ? 'You’ve reached the limit for one person. Wait a minute first.' : 'That didn’t reach the server.') + ' <button type="button" class="font-medium underline underline-offset-2">Try again</button></p>';
    else if (st === 'file-large') body = empty('This file is too large to look up its names. The limit is 512 KB.');
    else if (st === 'none') body = empty('No definition or reference in this repository.<br>It may come from a dependency. ' + SEARCH + '.');
    else {
      body += heading(defs.length > 1 ? 'Definitions' : 'Definition', defs.length > 1 ? defs.length : '');
      body += defs.length ? '<ul>' + defs.map(function (d) { return def(d, name); }).join('') + '</ul>'
        : '<p class="px-4 pb-2 text-[12.5px] text-muted-foreground">' + (st === 'reading' ? 'Not in this file.' : folder ? 'Not in this folder.' : 'Not defined in this repository. It may come from a dependency.') + '</p>';
      body += '<div class="mt-2 border-t border-border">' + heading('References', s.more && st !== 'reading' && !folder ? s.more + '+' : count) + '<ul class="pb-2">' + refs(list, name) + '</ul></div>';
      if (s.more && st !== 'reading' && !folder) body += '<p class="border-t border-border px-4 py-2 text-[12px] text-muted-foreground">Showing the first ' + s.more + '. ' + SEARCH + '.</p>';
    }
    box.innerHTML = top('<h2 id="symbol-box-title" class="min-w-0 truncate font-mono text-[13px] font-semibold">' + esc(name) + '</h2>', bare ? '' : s.kind) + body;
    open(bare ? '[data-symbol-close]' : '[data-row]');
  }
  var REPO = [
    ['ParseConfig', 'function', 'internal/config/config.go'], ['parseConfigFile', 'function', 'internal/config/file.go'], ['ParseTrustedProxies', 'function', 'internal/middleware/client_ip.go'],
    ['parsePullNumber', 'function', 'internal/handler/pull_handler.go'], ['ParseLFSPointer', 'function', 'internal/service/lfs_pointer.go'], ['parsePage', 'function', 'internal/handler/helpers.go', 3],
    ['ConfigFile', 'type', 'internal/config/file.go'], ['configPath', 'variable', 'cmd/server/main.go'], ['ParseMode', 'field', 'internal/config/config.go'],
    ['PageBlob', 'method', 'internal/handler/code_page_handler.go'], ['PageBlame', 'method', 'internal/handler/code_page_handler.go'], ['PageTree', 'method', 'internal/handler/code_page_handler.go'],
    ['Get', 'method', 'internal/service/pull_service.go', 4], ['GetByOwnerAndName', 'method', 'internal/store/repo_store.go'], ['RequireScope', 'function', 'internal/middleware/auth.go'],
    ['New', 'function', 'internal/router/router.go'], ['NewSymbolService', 'function', 'internal/service/symbol_service.go'], ['PullRequest', 'struct', 'internal/model/pull_request.go'],
    ['Scopes', 'field', 'internal/model/access_token.go'], ['pageRoutes', 'function', 'internal/router/pages.go'], ['homePage', 'function', 'internal/router/pages.go'],
    ['pageTitle', 'function', 'internal/view/pages/helpers.go'], ['pagerURL', 'function', 'internal/view/pages/helpers.go', 2]
  ];
  var FOLDER = { blob: 'internal/router', blame: 'internal/router', tree: 'internal/view/pages', repo: '' }[page];
  if (FOLDER === undefined) FOLDER = 'internal/handler';
  var IN_FOLDER = FOLDER ? 'Showing <span class="font-mono">' + FOLDER + '</span> only.' : 'Showing the top folder only.';
  var FIND = { 'find-results': 'pars', 'find-words': 'pCF', 'find-reading': 'pars', 'find-large': 'page', 'find-busy': 'page', 'find-none': 'zebra', 'find-limited': 'pars', 'find-error': 'pars' };

  function match(name, q) {
    if (!q) return { rank: 0, at: [] };
    var low = name.toLowerCase(), i = low.indexOf(q.toLowerCase()), at = [], k, parts;
    if (i >= 0) {
      for (k = i; k < i + q.length; k++) at.push(k);
      return { rank: low === q.toLowerCase() ? 0 : i === 0 ? 1 : 2, at: at };
    }
    parts = name.match(/[A-Z]+(?![a-z])|[A-Z]?[a-z]+|[0-9]+/g) || [];
    var starts = [], from = 0;
    parts.forEach(function (w) { var s = name.indexOf(w, from); starts.push([s, w.toLowerCase()]); from = s + w.length; });
    var rest = q.toLowerCase().replace(/_/g, '');
    function walk(n, left, hit) {
      if (!left) return hit;
      for (; n < starts.length; n++) for (var len = Math.min(left.length, starts[n][1].length); len > 0; len--) {
        if (starts[n][1].slice(0, len) !== left.slice(0, len)) continue;
        var own = []; for (var c = 0; c < len; c++) own.push(starts[n][0] + c);
        var found = walk(n + 1, left.slice(len), hit.concat(own));
        if (found) return found;
      }
      return null;
    }
    at = walk(0, rest, []);
    return at && { rank: 3, at: at };
  }
  function lit(name, at) {
    return name.split('').map(function (c, i) { return at.indexOf(i) >= 0 ? '<b class="font-semibold text-foreground underline decoration-primary decoration-2 underline-offset-[3px]">' + esc(c) + '</b>' : esc(c); }).join('');
  }
  function ranked(list, q) {
    return list.map(function (r) { return { r: r, m: match(r[0], q) }; }).filter(function (h) { return h.m; }).sort(function (a, b) { return a.m.rank - b.m.rank; });
  }

  function find(st) {
    var seen = {}, code = page !== 'repo' && page !== 'tree';
    if (code) words(function (w) { seen[w] = 1; });
    var all = Object.keys(seen).sort(function (a, b) { return a.toLowerCase() < b.toLowerCase() ? -1 : 1; });
    box.innerHTML = top('<h2 id="symbol-box-title" class="sr-only">Find symbol</h2><svg class="shrink-0 text-muted-foreground" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" aria-hidden="true"><circle cx="11" cy="11" r="7"></circle><path d="M20 20l-4-4"></path></svg>' +
      '<input id="symbol-field" type="text" autocomplete="off" autocapitalize="off" spellcheck="false" role="combobox" aria-expanded="true" aria-controls="symbol-names" aria-label="Find symbol" placeholder="Part of a function, type or other name…" class="h-11 min-w-0 flex-1 bg-transparent font-mono text-[13px] max-lg:text-base placeholder:font-sans placeholder:text-muted-foreground focus:outline-hidden"/>') +
      '<div data-find-note></div><div id="symbol-names" role="listbox" aria-label="Names"></div>';
    var field = box.querySelector('input'), list = box.querySelector('#symbol-names'), noteAt = box.querySelector('[data-find-note]'), at = 0;
    function options() { return Array.prototype.slice.call(list.querySelectorAll('[role=option]')); }
    function select(i) {
      var o = options();
      at = Math.max(0, Math.min(i, o.length - 1));
      o.forEach(function (li, n) { li.setAttribute('aria-selected', n === at); });
    }
    function option(name, hit, extra) {
      return '<li role="option" data-name="' + esc(name) + '" aria-selected="false" class="cursor-pointer px-4 py-1.5 max-lg:py-2.5 hover:bg-accent aria-selected:bg-accent">' +
        '<span class="flex items-baseline gap-3 min-w-0"><span class="min-w-0 truncate font-mono text-[12.5px] text-foreground/85">' + lit(name, hit) + '</span>' + extra + '</span></li>';
    }
    function group(title, rows) { return '<h3 class="px-4 pt-3 pb-1 text-xs font-medium text-muted-foreground">' + title + '</h3><ul role="group" aria-label="' + title + '" class="pb-2">' + rows + '</ul>'; }
    function status(html) { return '<p role="status" class="px-4 py-6 text-center text-[12.5px] text-muted-foreground">' + html + '</p>'; }
    function paint() {
      var typed = field.value.trim(), asks = typed.length >= 2 && /^[\w$]+$/.test(typed), folder = st === 'find-large' || st === 'find-busy';
      var here = ranked(all.map(function (n) { return [n]; }), typed).slice(0, asks ? 5 : 12), html = '', repo = [];
      if (asks && st !== 'find-error' && st !== 'find-limited') repo = ranked(REPO, typed).filter(function (h) { return !here.some(function (x) { return x.r[0] === h.r[0]; }) && (!folder || h.r[2].slice(0, h.r[2].lastIndexOf('/')) === FOLDER); });
      if (st === 'find-reading') repo = repo.slice(0, 3);
      var known = here.concat(repo).some(function (h) { return h.r[0] === typed; });
      noteAt.innerHTML = !asks ? '' : st === 'find-reading' ? note('Reading the repository… <span class="tabular-nums">1,204 of 2,814</span> files. More names may follow.', SPIN)
        : st === 'find-large' ? note('This repository is too large to search in full. ' + IN_FOLDER + '')
        : st === 'find-busy' ? note('The server is reading other repositories. ' + IN_FOLDER + ' <button type="button" class="font-medium text-foreground underline underline-offset-2">Try again</button>')
        : st === 'find-limited' ? note('You’ve reached the limit for one person. Wait a minute first.')
        : st === 'find-error' ? note('The rest of the repository couldn’t be searched. <button type="button" class="font-medium text-foreground underline underline-offset-2">Try again</button>') : '';
      if (here.length) html += group(diff ? 'In the files on screen' : 'In this file', here.map(function (h) { return option(h.r[0], h.m.at, ''); }).join(''));
      if (repo.length) html += group(folder ? 'In this folder' : 'In this repository', repo.slice(0, 20).map(function (h) {
        var cut = h.r[2].lastIndexOf('/') + 1;
        return option(h.r[0], h.m.at, '<span class="shrink-0 text-[12px] text-muted-foreground">' + h.r[1] + '</span><span class="ml-auto min-w-0 max-w-[55%] truncate text-right font-mono text-[12px] text-muted-foreground">' +
          (h.r[3] ? '<span class="font-sans">' + h.r[3] + ' definitions</span>' : '<span class="max-sm:hidden">' + esc(h.r[2].slice(0, cut)) + '</span>' + esc(h.r[2].slice(cut))) + '</span>');
      }).join('') + (st === 'find-results' ? '<li role="none" class="px-4 pt-1 text-[12px] text-muted-foreground">There are more. Type more of the name.</li>' : ''));
      if (asks && !known) html += (html ? '<div class="border-t border-border pt-1 pb-2">' : '') + (html ? '' : st === 'find-error' || st === 'find-limited' ? '' : status('No definition ' + (folder ? 'in this folder ' : '') + 'has “' + esc(typed) + '” in its name.')) +
        '<ul role="group" aria-label="Exact name">' + option(typed, [], '<span class="ml-auto shrink-0 text-[12px] text-muted-foreground">Look up this exact name</span>') + '</ul>' + (html ? '</div>' : '');
      if (!html) html = status(typed && !/^[\w$]+$/.test(typed) ? 'That isn’t a name.' : 'Type two letters or more of a name.');
      list.innerHTML = html;
      select(at);
      if (box.open) place();
    }
    function choose(li, jump) {
      if (!li) return;
      var name = li.dataset.name, r = REPO.find(function (x) { return x[0] === name; });
      if (!KNOWN[name] && r) KNOWN[name] = { kind: r[1], defs: [[r[2], 12, r[1] === 'function' ? 'func ' + name + '(' : name]], refs: [[r[2], [[40, 'Every other name in this mock has this one sample use of ' + name + '.']]]] };
      var k = KNOWN[name];
      if (jump && k && k.defs[0]) { location.href = href(k.defs[0][0], k.defs[0][1], k.defs[0][3]); return; }
      show(name);
    }
    field.addEventListener('input', function () { at = 0; paint(); });
    field.addEventListener('keydown', function (e) {
      var o = options(), n = o.length;
      if (e.key === 'Enter') { e.preventDefault(); choose(o[at], e.metaKey || e.ctrlKey); return; }
      if (!n || e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
      e.preventDefault(); e.stopPropagation();
      select((at + (e.key === 'ArrowDown' ? 1 : n - 1)) % n);
      o[at].scrollIntoView({ block: 'nearest' });
    });
    list.addEventListener('click', function (e) { var li = e.target.closest('[data-name]'); if (li) { e.stopPropagation(); choose(li, e.metaKey || e.ctrlKey); } });
    field.value = FIND[st] || '';
    paint();
    open('input');
  }
  function open(focus) {
    if (!box.open) { back = document.activeElement; if (small.matches) box.showModal(); else box.show(); }
    box.scrollTop = 0;
    place();
    var f = box.querySelector(focus);
    if (f) f.focus({ preventScroll: true });
  }
  function place() {
    box.style.cssText = '';
    if (small.matches || !anchor) return;
    var r = anchor(), h = box.offsetHeight, below = innerHeight - r.bottom - 14, over = r.top - 14;
    var above = below < Math.min(h, 280) && over > below;
    box.style.maxHeight = Math.min(480, Math.max(above ? over : below, 160)) + 'px';
    h = box.offsetHeight;
    box.style.top = Math.max(8, above ? r.top - 6 - h : r.bottom + 6) + 'px';
    box.style.left = Math.max(8, Math.min(r.left, innerWidth - box.offsetWidth - 8)) + 'px';
  }

  function currentPath() { return document.querySelector('main').dataset.path || 'internal/router/router.go'; }
  function lineOf(name) {
    var n = 1;
    if (diff) return n;
    Array.prototype.some.call(document.querySelectorAll('main .hl tr'), function (tr, i) { if (tr.textContent.indexOf(name) >= 0) { n = i + 1; return true; } });
    return n;
  }
  function named(node) {
    var span = node.parentElement && node.parentElement.closest('[class*="hl-"]');
    return !span || !/\bhl-(k|c|s|m|l)/.test(span.className);
  }
  function supported(el) {
    var file = el.closest('.diff-file, details, article');
    var head = file && file.querySelector('.diff-file-header');
    return !head || !/\.(md|sql|json)\b/.test(head.textContent);
  }
  function words(fn) {
    document.querySelectorAll('main ' + CODE).forEach(function (td) {
      if (!td.offsetParent || !supported(td)) return;
      var walk = document.createTreeWalker(td, NodeFilter.SHOW_TEXT), t;
      while ((t = walk.nextNode())) if (named(t)) (t.data.match(/[A-Za-z_][\w$]*/g) || []).forEach(function (w) { if (w.length > 1 && !SKIP.test(w)) fn(w); });
    });
  }
  var SKIP = /^(package|import|func|return|if|for|range|nil|var|const|type|interface|struct|string|error|int|int64|bool|err)$/;
  function at(x, y) {
    var pos = document.caretPositionFromPoint ? document.caretPositionFromPoint(x, y) : null, node, offset;
    if (pos) { node = pos.offsetNode; offset = pos.offset; }
    else if (document.caretRangeFromPoint && (pos = document.caretRangeFromPoint(x, y))) { node = pos.startContainer; offset = pos.startOffset; }
    if (!node || node.nodeType !== 3 || !node.parentElement.closest('main') || !node.parentElement.closest(CODE) || !supported(node.parentElement) || !named(node)) return null;
    var re = /[A-Za-z_][\w$]*/g, m;
    while ((m = re.exec(node.data))) {
      if (offset < m.index || offset > m.index + m[0].length) continue;
      var range = document.createRange();
      range.setStart(node, m.index); range.setEnd(node, m.index + m[0].length);
      var r = range.getBoundingClientRect();
      if (x < r.left - 1 || x > r.right + 1 || SKIP.test(m[0])) return null;
      return { name: m[0], range: range, old: !!node.parentElement.closest('.bg-diff-del') };
    }
    return null;
  }

  var css = document.createElement('style');
  css.textContent = '::highlight(cz-symbol){text-decoration:underline;text-decoration-thickness:1px;text-underline-offset:3px}::highlight(cz-symbol-target){background-color:hsl(var(--code-target)/var(--code-target-name))}';
  document.head.appendChild(css);
  function underline(hit, td) {
    if (!window.Highlight) return;
    if (hit) CSS.highlights.set('cz-symbol', new Highlight(hit.range)); else CSS.highlights.delete('cz-symbol');
    if (td) td.style.cursor = hit ? 'pointer' : '';
  }
  var went = sessionStorage.getItem('mock-symbol');
  function arrive() {
    var line = location.hash && document.getElementById(location.hash.slice(1)), row = line && line.closest('tr'), ranges = [], t;
    if (!window.Highlight || !row || !went) return;
    row.querySelectorAll(CODE).forEach(function (td) {
      var walk = document.createTreeWalker(td, NodeFilter.SHOW_TEXT);
      while ((t = walk.nextNode())) {
        var i = t.data.search(new RegExp('\\b' + went + '\\b')), r = document.createRange();
        if (i < 0) continue;
        r.setStart(t, i); r.setEnd(t, i + went.length); ranges.push(r);
      }
    });
    CSS.highlights.set('cz-symbol-target', new Highlight(...ranges));
  }
  addEventListener('load', arrive);
  addEventListener('hashchange', arrive);
  document.addEventListener('pointermove', function (e) {
    if (e.pointerType !== 'mouse' || box.contains(e.target)) return;
    var td = e.target.closest && e.target.closest(CODE);
    underline(td && !e.buttons ? at(e.clientX, e.clientY) : null, td);
  });
  document.addEventListener('click', function (e) {
    if (e.target.closest('[data-symbol-close]') || (e.target === box && small.matches)) { box.close(); return; }
    if (e.target.closest('[data-symbol-find]')) { var b = e.target.closest('[data-symbol-find]'); anchor = function () { return b.getBoundingClientRect(); }; find(); return; }
    if (box.contains(e.target)) { if (e.target.closest('[data-row]')) { went = box.querySelector('h2').textContent; sessionStorage.setItem('mock-symbol', went); box.close(); setTimeout(arrive); } return; }
    if (!e.target.closest(CODE) || !getSelection().isCollapsed) return;
    var hit = at(e.clientX, e.clientY);
    if (!hit) return;
    var s = KNOWN[hit.name];
    if ((e.metaKey || e.ctrlKey) && s && s.defs[0]) { location.href = href(s.defs[0][0], s.defs[0][1], s.defs[0][3]); return; }
    anchor = function () { return hit.range.getBoundingClientRect(); };
    show(hit.name, '', hit.old);
  });
  document.addEventListener('pointerdown', function (e) { if (box.open && !small.matches && !box.contains(e.target) && !e.target.closest('#mock-sheet')) box.close(); });
  box.addEventListener('close', function () { if (!box.open && back && back.isConnected) back.focus({ preventScroll: true }); });
  box.addEventListener('keydown', function (e) {
    if (e.key === 'Escape') { e.preventDefault(); box.close(); return; }
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
    var rows = Array.prototype.slice.call(box.querySelectorAll('[data-row]')), i = rows.indexOf(document.activeElement);
    if (!rows.length) return;
    e.preventDefault();
    rows[Math.max(0, Math.min(rows.length - 1, i + (e.key === 'ArrowDown' ? 1 : -1)))].focus();
  });
  document.addEventListener('keydown', function (e) {
    if (e.key !== 's' || e.metaKey || e.ctrlKey || e.altKey || box.open || document.querySelector('dialog[open]') || /^(INPUT|TEXTAREA|SELECT)$/.test(e.target.tagName) || e.target.isContentEditable) return;
    var b = Array.prototype.find.call(document.querySelectorAll('[data-symbol-find]'), function (x) { return x.offsetParent; });
    if (b) { e.preventDefault(); b.click(); }
  });
  addEventListener('resize', function () { if (box.open) place(); });
  addEventListener('scroll', function () { if (box.open) place(); }, { passive: true });

  if (state !== null) addEventListener('load', function () {
    if (state === 'find' || FIND[state]) {
      var button = Array.prototype.find.call(document.querySelectorAll('[data-symbol-find]'), function (x) { return x.offsetParent; });
      anchor = function () { return button.getBoundingClientRect(); };
      find(state);
      return;
    }
    if (page === 'repo' || page === 'tree') return;
    var name = STATE_NAME[state] || DEFAULT;
    var second = page === 'pr_files' && document.querySelector('#diff-files-list a[href="#diff-2"]');
    if (second) second.click();
    var td = Array.prototype.find.call(document.querySelectorAll('main ' + CODE), function (c) { return c.offsetParent && supported(c) && new RegExp('\\b' + name + '\\b').test(c.textContent) && !/^\s*[+-]?\/\//.test(c.textContent); });
    if (td) {
      var walk = document.createTreeWalker(td, NodeFilter.SHOW_TEXT), t, r = document.createRange();
      while ((t = walk.nextNode())) { var i = t.data.search(new RegExp('\\b' + name + '\\b')); if (i >= 0) { r.setStart(t, i); r.setEnd(t, i + name.length); break; } }
      td.scrollIntoView({ block: 'center' });
      anchor = function () { return r.getBoundingClientRect(); };
      underline({ range: r });
    }
    show(name, state);
  });
})();
