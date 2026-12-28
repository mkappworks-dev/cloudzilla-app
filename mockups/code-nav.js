// Makes the code pages browsable: ?path= says which folder tree.html, or which file blob.html and blame.html, shows.
// Contents other than router.go and access-control.md are short samples. Between those three pages a click swaps <main>
// and keeps the file tree, so nothing reloads.
(function () {
  var page, path, layout, aside, treeHidden = false, mobileOpen = false, visit = 0, sources = {};
  var HOME = { tree: 'internal/view/pages', blob: 'internal/router/router.go', blame: 'internal/router/router.go' };
  var STATE_HOME = {
    markdown: 'docs/access-control.md', image: 'docs/images/home.png', svg: 'docs/images/logo.svg', 'lfs-image': 'docs/images/home.png',
  };
  function readAddress() {
    var query = new URLSearchParams(location.search);
    page = (location.pathname.split('/').pop() || '').replace('.html', '');
    var home = page === 'blob' && STATE_HOME[query.get('state')] || HOME[page];
    path = (query.get('path') || home || '').replace(/^\/+|\/+$/g, '');
  }

  var FILES = [
    '.github/workflows/ci.yml', '.github/workflows/release.yml',
    'cmd/server/main.go',
    'docs/access-control.md', 'docs/git-transport.md', 'docs/images/home.png', 'docs/images/logo.svg',
    'internal/handler/code_handler.go', 'internal/handler/repo_handler.go',
    'internal/router/router.go', 'internal/router/router_test.go',
    'internal/service/code_service.go', 'internal/service/repo_service.go',
    'internal/store/repo_store.go',
    'internal/view/components/avatar.templ', 'internal/view/components/sidebar.templ',
    'internal/view/fragments/org_subnav.templ',
    'internal/view/layout/layout.templ',
    'internal/view/pages/blame.templ', 'internal/view/pages/blob.templ', 'internal/view/pages/commits.templ',
    'internal/view/pages/contributors.templ', 'internal/view/pages/dependencies.templ', 'internal/view/pages/helpers.go',
    'internal/view/pages/repo.templ', 'internal/view/pages/tree.templ',
    'tailwind/input.css',
    '.gitignore', 'CLAUDE.md', 'Makefile', 'README.md', 'go.mod', 'go.sum',
  ];
  var COMMITS = {
    components: ['feat: add mini chart and sparkline components', '3 hours ago'],
    fragments: ['tech: split repo subnav into its own fragment', '5 months ago'],
    layout: ['fix: keep the footer pinned on short pages', '3 weeks ago'],
    pages: ['feat: add publish step to promote draft releases to published', '2 hours ago'],
    'blame.templ': ['fix: dot-mark consecutive blame lines from one commit', 'May 5, 2026'],
    'blob.templ': ['tech: port blob viewer to design system', '2 hours ago'],
    'commits.templ': ['feat: group commit history by day', 'Apr 29, 2026'],
    'contributors.templ': ['fix: dedupe contributors by author email', 'Apr 29, 2026'],
    'dependencies.templ': ['feat: scan manifests for the dependency graph', 'Apr 21, 2026'],
    'helpers.go': ['tech: move humanBytes next to the blob page', 'Apr 18, 2026'],
  };
  var DIR_ICON = '<path d="M10 4H4c-1.1 0-2 .9-2 2v12c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V8c0-1.1-.9-2-2-2h-8l-2-2z"></path>';
  var FILE_ICON = '<path d="M14 2H6a2 2 0 00-2 2v16a2 2 0 002 2h12a2 2 0 002-2V8z"></path><polyline points="14 2 14 8 20 8"></polyline>';

  function esc(s) { return s.replace(/[&<>"]/g, function (c) { return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]; }); }
  function url(kind, p) { return p ? kind + '.html?path=' + encodeURIComponent(p).replace(/%2F/g, '/') : 'repo.html'; }
  function base(p) { return p.split('/').pop(); }
  function icon(dir, size, cls) {
    return dir
      ? '<svg style="color:#6ea8fe" width="' + size + '" height="' + size + '" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true" focusable="false">' + DIR_ICON + '</svg>'
      : '<svg class="shrink-0 ' + cls + '" width="' + size + '" height="' + size + '" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true" focusable="false">' + FILE_ICON + '</svg>';
  }
  function children(dir) {
    var prefix = dir ? dir + '/' : '', dirs = [], files = [];
    FILES.forEach(function (f) {
      if (f.indexOf(prefix) !== 0) return;
      var rest = f.slice(prefix.length), name = rest.split('/')[0];
      if (rest === name) files.push(name); else if (dirs.indexOf(name) < 0) dirs.push(name);
    });
    return dirs.map(function (n) { return { name: n, path: prefix + n, dir: true }; })
      .concat(files.map(function (n) { return { name: n, path: prefix + n }; }));
  }

  function treeItems(dir, depth) {
    return children(dir).map(function (e) {
      var pad = 8 + depth * 12;
      if (!e.dir) {
        var here = e.path === path;
        return '<li data-name="' + e.name + '" role="treeitem"><a href="' + url('blob', e.path) + '"' + (here ? ' aria-current="page"' : '') +
          ' class="flex items-center gap-1 py-[3px] rounded-sm text-[12.5px] ' + (here ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground hover:bg-muted/50') +
          '" style="padding-left: ' + pad + 'px"><span class="shrink-0 w-5"></span>' + icon(false, 13, 'text-muted-foreground/50') + '<span class="truncate font-mono">' + e.name + '</span></a></li>';
      }
      var open = (path + '/').indexOf(e.path + '/') === 0;
      return '<li data-name="' + e.name + '" role="treeitem" data-tree-dir aria-expanded="' + open + '"><div class="flex items-center gap-0.5 rounded-sm hover:bg-muted/50" style="padding-left: ' + pad + 'px">' +
        '<button type="button" data-tree-toggle class="shrink-0 h-5 w-5 flex items-center justify-center text-muted-foreground" aria-label="Toggle folder" title="Toggle folder"><svg class="transition-transform' + (open ? ' rotate-90' : '') +
        '" width="10" height="10" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" aria-hidden="true" focusable="false"><path d="M9 6l6 6-6 6"></path></svg></button>' +
        '<a href="' + url('tree', e.path) + '" class="flex items-center gap-1 py-[3px] flex-1 min-w-0 text-muted-foreground hover:text-foreground text-[12.5px]">' + icon(true, 13) + '<span class="truncate">' + e.name + '</span></a></div>' +
        '<ol role="group"' + (open ? '' : ' hidden') + '>' + treeItems(e.path, depth + 1) + '</ol></li>';
    }).join('');
  }

  var CODE_SERVICE = [
    'package service', '', 'import (', '\t"context"', '\t"errors"', '\t"io"', ')', '',
    'const (', '\tmaxBlobBytes = 1 << 20', '\tmaxTreeDepth = 64', ')', '',
    'var ErrEmptyRepo = errors.New("repository is empty")', '',
    'type CodeLine struct {', '\tNum  int', '\tText string', '\tHTML string', '}', '',
    'type BlobResult struct {', '\tPath     string', '\tLines    []CodeLine', '\tSize     int64', '\tIsBinary bool', '}', '',
    'func (b *BlobResult) Truncated() bool {', '\treturn b.Size > maxBlobBytes', '}', '',
    'func (b *BlobResult) LineCount() int {', '\treturn len(b.Lines)', '}', '',
    'func (s *CodeService) GetBlob(ctx context.Context, v RefView, ref, path string) (*BlobResult, error) {',
    '\trepo, err := s.openView(ctx, v)', '\tif err != nil {', '\t\treturn nil, err', '\t}',
    '\tcommit, err := s.resolve(ctx, repo, ref)', '\tif err != nil {', '\t\treturn nil, err', '\t}',
    '\treturn s.readBlob(ctx, commit, path)', '}', '',
    'func (s *CodeService) GetTree(ctx context.Context, v RefView, ref, dir string) ([]TreeEntry, error) {',
    '\trepo, err := s.openView(ctx, v)', '\tif err != nil {', '\t\treturn nil, err', '\t}',
    '\tw := &treeWalk{repo: repo, limit: maxTreeDepth}', '\treturn w.entries(ctx, dir)', '}', '',
    'func (s *CodeService) resolve(ctx context.Context, repo *Repository, ref string) (*Commit, error) {',
    '\tif repo.Empty() {', '\t\treturn nil, ErrEmptyRepo', '\t}', '\treturn repo.Commit(ctx, ref)', '}', '',
    'type treeWalk struct {', '\trepo  *Repository', '\tlimit int', '\tseen  map[string]bool', '}', '',
    'func (w *treeWalk) entries(ctx context.Context, dir string) ([]TreeEntry, error) {',
    '\tvar visit func(dir string, depth int) error', '\tvar found []TreeEntry',
    '\tvisit = func(dir string, depth int) error {', '\t\tif depth > w.limit || w.seen[dir] {', '\t\t\treturn nil', '\t\t}',
    '\t\tw.seen[dir] = true', '\t\tfound = append(found, w.list(dir)...)', '\t\treturn ctx.Err()', '\t}',
    '\treturn found, visit(dir, 0)', '}', '',
    'func (w *treeWalk) list(dir string) []TreeEntry {', '\treturn w.repo.Entries(dir)', '}', '',
    'func (w *treeWalk) reset() {', '\tw.seen = map[string]bool{}', '}', '',
    'func (s *CodeService) readBlob(ctx context.Context, c *Commit, path string) (*BlobResult, error) {',
    '\tr, err := c.Open(path)', '\tif err != nil {', '\t\treturn nil, err', '\t}', '\tdefer r.Close()',
    '\tdata, err := io.ReadAll(io.LimitReader(r, maxBlobBytes+1))', '\tif err != nil {', '\t\treturn nil, err', '\t}',
    '\treturn &BlobResult{Path: path, Lines: splitLines(data), Size: r.Size()}, ctx.Err()', '}', '',
    'type lineScanner interface {', '\tNext() bool', '\tLine() CodeLine', '}', '',
    'func splitLines(data []byte) []CodeLine {', '\tvar lines []CodeLine', '\tfor s := newScanner(data); s.Next(); {', '\t\tlines = append(lines, s.Line())', '\t}', '\treturn lines', '}', '',
    'func looksBinary(data []byte) bool {', '\tfor _, b := range data[:min(len(data), 8000)] {', '\t\tif b == 0 {', '\t\t\treturn true', '\t\t}', '\t}', '\treturn false', '}',
  ].join('\n');
  function sample(p) {
    if (p === 'internal/service/code_service.go') return CODE_SERVICE;
    var name = base(p), ext = name.split('.').pop(), dir = p.split('/').slice(-2)[0], stem = name.replace(/\.[^.]+$/, '');
    var fn = stem.split(/[_-]/).map(function (w) { return w.charAt(0).toUpperCase() + w.slice(1); }).join('');
    if (name === 'go.mod') return 'module github.com/mkappworks-dev/cloudzilla-app\n\ngo 1.26\n\nrequire (\n\tgithub.com/a-h/templ v0.3.960\n\tgithub.com/go-chi/chi/v5 v5.2.3\n\tgithub.com/jmoiron/sqlx v1.4.0\n)';
    if (name === 'go.sum') return 'github.com/a-h/templ v0.3.960 h1:sample=\ngithub.com/go-chi/chi/v5 v5.2.3 h1:sample=\ngithub.com/jmoiron/sqlx v1.4.0 h1:sample=';
    if (name === 'Makefile') return 'dev:\n\t@air\n\nbuild:\n\tgo build -o dist/cloudzilla ./cmd/server\n\ntest:\n\tgo test ./...';
    if (name === '.gitignore') return 'bin/\ndist/\ntmp/\ngit-repos/\nstorage/\n.worktrees/';
    if (ext === 'yml') return 'name: ' + stem + '\non:\n  push:\n    branches: [main]\njobs:\n  ' + stem + ':\n    runs-on: linux\n    steps:\n      - run: make test';
    if (ext === 'css') return '@import "tailwindcss";\n\n@source "../internal/view/**/*.templ";\n\n@theme {\n  --font-sans: "Geist", sans-serif;\n}';
    if (ext === 'svg') return '<svg xmlns="http://www.w3.org/2000/svg" width="96" height="96" viewBox="0 0 96 96">\n  <circle cx="48" cy="48" r="40" fill="#17181b"/>\n</svg>';
    if (ext === 'md') return '# ' + title(p) + '\n\n' + intro(p);
    if (ext === 'templ') return 'package ' + dir + '\n\ntempl ' + fn + '(data view.' + fn + 'Data) {\n\t<section class="rounded-md border border-border bg-card">\n\t\t<h2>{ data.Title }</h2>\n\t</section>\n}';
    if (/_test\.go$/.test(name)) return 'package ' + dir + '\n\nimport "testing"\n\nfunc Test' + fn.replace(/Test$/, '') + '(t *testing.T) {\n\tif got := New(nil); got == nil {\n\t\tt.Fatal("New returned nil")\n\t}\n}';
    if (ext === 'go') return 'package ' + (name === 'main.go' ? 'main' : dir) + '\n\nimport "context"\n\n// ' + fn + ' is a sample for this mock.\nfunc ' + fn + '(ctx context.Context) error {\n\treturn ctx.Err()\n}';
    return name;
  }
  function title(p) { var s = base(p).replace(/\.md$/, '').replace(/-/g, ' '); return /^[A-Z]+$/.test(s) ? s : s.charAt(0).toUpperCase() + s.slice(1); }
  function intro(p) { return 'Sample text for ' + p + '.'; }
  function paint(line) {
    if (/^\s*(\/\/|#\s)/.test(line)) return '<span class="hl-c">' + esc(line) + '</span>';
    return line.split(/("[^"]*")/).map(function (part, i) {
      return i % 2 ? '<span class="hl-s">' + esc(part) + '</span>'
        : esc(part).replace(/\b(package|import|func|return|if|for|range|defer|type|struct|interface|const|var|templ|module|require)\b(?![-=])/g, '<span class="hl-k">$1</span>');
    }).join('') || ' ';
  }

  var FILE_LINK = 'flex items-center gap-1 py-[3px] rounded-sm text-[12.5px] ';
  function setOpen(li, open) {
    li.setAttribute('aria-expanded', String(open));
    li.querySelector(':scope > ol').hidden = !open;
    li.querySelector('[data-tree-toggle] svg').classList.toggle('rotate-90', open);
  }
  function renderTree() {
    aside.hidden = treeHidden && !mobileOpen;
    aside.classList.toggle('max-md:hidden', !mobileOpen);
    aside.classList.toggle('md:hidden', treeHidden);
    layout.classList.toggle('md:grid-cols-[260px_1fr]', !treeHidden);
    layout.classList.toggle('grid-cols-1', treeHidden);
    // tree.templ: on a phone the open tree replaces the listing it repeats.
    var listing = document.querySelector('[data-tree-listing]');
    if (listing) listing.classList.toggle('max-md:hidden', mobileOpen);
    layout.querySelectorAll('[data-tree-show]').forEach(function (b) { b.hidden = !treeHidden; });
    layout.querySelectorAll('[data-tree-mobile]').forEach(function (b) { b.setAttribute('aria-expanded', String(mobileOpen)); });
  }
  function wireTree() {
    var dirs = aside.querySelectorAll('[data-tree-dir]');
    function all(open) { return function () { dirs.forEach(function (li) { setOpen(li, open); }); }; }
    dirs.forEach(function (li) {
      li.querySelector('[data-tree-toggle]').addEventListener('click', function () { setOpen(li, li.getAttribute('aria-expanded') !== 'true'); });
    });
    aside.querySelector('[data-tree-expand]').addEventListener('click', all(true));
    aside.querySelector('[data-tree-collapse]').addEventListener('click', all(false));
    aside.querySelector('[data-tree-hide]').addEventListener('click', function () {
      if (mobileOpen) mobileOpen = false; else treeHidden = true;
      renderTree();
    });
    var filter = aside.querySelector('[data-tree-filter]');
    filter.addEventListener('input', function () {
      var q = filter.value.toLowerCase();
      function hit(li) { return li.dataset.name.toLowerCase().indexOf(q) >= 0; }
      aside.querySelectorAll('li[role=treeitem]').forEach(function (li) {
        var kid = Array.prototype.some.call(li.querySelectorAll('li[data-name]'), hit);
        li.hidden = !!q && !hit(li) && !kid;
        if (q && kid) setOpen(li, true);
      });
    });
  }
  function showTree() {
    layout = document.querySelector('[data-tree-layout]');
    if (!layout) return;
    var fresh = layout.querySelector('[data-file-tree]');
    if (!aside) {
      aside = fresh;
      aside.querySelector('[role=tree]').innerHTML = treeItems('', 0);
      wireTree();
    } else if (fresh !== aside) {
      fresh.replaceWith(aside);
      aside.querySelectorAll('a[href^="blob.html"]').forEach(function (a) {
        var here = a.getAttribute('href') === url('blob', path);
        a.className = FILE_LINK + (here ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground hover:bg-muted/50');
        if (here) a.setAttribute('aria-current', 'page'); else a.removeAttribute('aria-current');
      });
      aside.querySelectorAll('[data-tree-dir]').forEach(function (li) {
        var dir = decodeURIComponent(li.querySelector('a').getAttribute('href').split('path=')[1]);
        if ((path + '/').indexOf(dir + '/') === 0) setOpen(li, true);
      });
    }
    layout.querySelectorAll('[data-tree-show]').forEach(function (b) { b.addEventListener('click', function () { treeHidden = false; renderTree(); }); });
    layout.querySelectorAll('[data-tree-mobile]').forEach(function (b) { b.addEventListener('click', function () { mobileOpen = !mobileOpen; renderTree(); }); });
    renderTree();
  }

  function setup() {
    readAddress();
    if (page !== 'repo') showTree();
    document.querySelector('main').dataset.path = path;
    var crumbs = document.getElementById(page + '-title');
    if (crumbs) {
      var parts = path.split('/');
      crumbs.innerHTML = ['<a href="repo.html" class="text-muted-foreground hover:text-foreground hover:underline">cloudzilla</a>'].concat(parts.map(function (n, i) {
        return i === parts.length - 1 ? '<span class="font-semibold wrap-anywhere">' + esc(n) + '</span>'
          : '<a href="' + url('tree', parts.slice(0, i + 1).join('/')) + '" class="text-muted-foreground hover:text-foreground hover:underline">' + esc(n) + '</a>';
      })).join('<span class="text-muted-foreground" aria-hidden="true">/</span>');
      document.title = path + ' · mkappworks/cloudzilla — Cloudzilla';
      document.querySelectorAll('[data-ref]').forEach(function (a) { a.href = url(page, path); });
    }

    if (page === 'repo') {
      document.querySelectorAll('main a[href="tree.html"], main a[href="blob.html"]').forEach(function (a) {
        a.href = url(a.getAttribute('href').replace('.html', ''), a.textContent.trim());
      });
    }

    if (page === 'tree') {
      document.querySelector('[data-tree-listing] tbody').innerHTML = children(path).map(function (e) {
        var c = COMMITS[e.name] || COMMITS.pages;
        return '<tr class="border-b border-border transition-colors hover:bg-accent"><td class="px-4 py-2.5 align-middle w-8">' + icon(e.dir, 16, 'text-muted-foreground') + '</td>' +
          '<th scope="row" class="px-4 py-2.5 align-middle font-normal text-left"><a href="' + url(e.dir ? 'tree' : 'blob', e.path) + '" class="text-[13px] font-medium hover:underline">' + e.name + '</a></th>' +
          '<td class="px-4 py-2.5 align-middle text-[12px] text-muted-foreground"><div class="flex items-center justify-between gap-3"><span class="max-sm:hidden truncate">' + c[0] + '</span><span class="shrink-0">' + c[1] + '</span></div></td></tr>';
      }).join('') || '<tr><td colspan="3" class="px-4 py-8 text-center text-[13px] text-muted-foreground">No folder at this path.</td></tr>';
      document.querySelectorAll('a[href*="_file.html?dir="]').forEach(function (a) { a.href = a.getAttribute('href').split('?')[0] + '?dir=' + path; });

      var finder = document.getElementById('file-finder');
      var results = document.createElement('section');
      results.className = 'rounded-md border border-border bg-card overflow-hidden';
      results.setAttribute('aria-label', 'File search results');
      results.hidden = true;
      layout.after(results);
      finder.addEventListener('input', function () {
        var q = finder.value.trim().toLowerCase();
        layout.hidden = !!q;
        results.hidden = !q;
        results.innerHTML = FILES.filter(function (f) { return f.toLowerCase().indexOf(q) >= 0; }).map(function (f) {
          return '<a href="' + url('blob', f) + '" class="flex items-center gap-2 px-4 py-1.5 text-[13px] border-b border-border last:border-b-0 hover:bg-accent">' + icon(false, 14, 'text-muted-foreground') + '<span class="font-mono truncate">' + f + '</span></a>';
        }).join('') || '<p class="px-4 py-8 text-center text-[12px] text-muted-foreground">No files match your search.</p>';
      });
    }

    if (page === 'blob' || page === 'blame') {
      var other = page === 'blob' ? 'blame' : 'blob';
      document.querySelectorAll('main a[href="' + other + '.html"]').forEach(function (a) { a.href = url(other, path); });
      if (path === 'internal/router/router.go') return;
      var text = document.querySelector('main').dataset.source = sample(path), lines = text.split('\n'), n = 0;
      document.getElementById(page + '-heading').textContent = (page === 'blob' ? 'Contents of ' : 'Blame for ') + path;
      var table = document.querySelector('main .hl table');
      table.caption.textContent = document.getElementById(page + '-heading').textContent;
      for (var last = table.tBodies[0].lastElementChild, i = table.tBodies[0].rows.length + 1; page === 'blob' && i <= lines.length; i++) {
        var more = last.cloneNode(true), link = more.querySelector('a');
        more.id = 'L' + i;
        link.setAttribute('href', '#L' + i);
        link.textContent = i;
        table.tBodies[0].append(more);
      }
      Array.prototype.slice.call(table.tBodies[0].rows).forEach(function (tr) {
        if (n >= lines.length) { tr.remove(); return; }
        if (tr.querySelector('a[href^="#L"]')) tr.lastElementChild.innerHTML = paint(lines[n++]);
      });
      var size = lines.length + (lines.length === 1 ? ' line' : ' lines');
      if (page === 'blame') { document.querySelector('#blame-heading ~ header > span').textContent = size; return; }
      document.querySelector('[data-meta]').textContent = size + ' · ' + new Blob([text]).size + ' B';
      if (/\.md$/.test(path) && path !== 'docs/access-control.md') {
        document.querySelector('[data-md-preview]').innerHTML = '<h1>' + esc(title(path)) + '</h1><p>' + esc(intro(path)) + '</p>';
      }
      document.querySelector('#blob-delete-dialog .break-all').textContent = path;
      document.getElementById('blob-delete-message').placeholder = 'Delete ' + path;
    }
  }
  setup();
  if (page === 'repo') return;

  function closeMenus(except) {
    document.querySelectorAll('main [data-dropdown]').forEach(function (d) {
      if (d === except) return;
      d.querySelector('[data-dropdown-panel]').hidden = true;
      d.querySelector('[data-dropdown-btn]').setAttribute('aria-expanded', 'false');
    });
  }
  document.addEventListener('click', function (e) {
    var btn = e.target.closest('main [data-dropdown-btn]'), menu = btn && btn.closest('[data-dropdown]');
    if (!btn && e.target.closest('main [data-dropdown-panel]')) return;
    closeMenus(menu);
    if (!menu) return;
    var panel = menu.querySelector('[data-dropdown-panel]');
    panel.hidden = !panel.hidden;
    btn.setAttribute('aria-expanded', String(!panel.hidden));
  });
  document.addEventListener('keydown', function (e) { if (e.key === 'Escape') closeMenus(); });
  document.addEventListener('input', function (e) {
    if (!e.target.matches('[data-ref-filter]')) return;
    var q = e.target.value.toLowerCase();
    e.target.closest('[data-dropdown-panel]').querySelectorAll('[data-ref]').forEach(function (a) {
      a.hidden = !!q && a.dataset.ref.toLowerCase().indexOf(q) < 0;
    });
  });

  function source(kind) {
    return sources[kind] = sources[kind] || fetch(kind + '.html').then(function (r) { return r.text(); });
  }
  ['tree', 'blob', 'blame'].forEach(source);
  function show(address, push) {
    var turn = ++visit;
    source(address.split(/[/.?]/).filter(Boolean)[0]).then(function (html) {
      if (turn !== visit) return;
      if (push) history.pushState(null, '', address);
      var scroller = aside && aside.querySelector('[role=tree]'), top = scroller && scroller.scrollTop;
      var focused = aside && aside.contains(document.activeElement) && document.activeElement;
      var next = new DOMParser().parseFromString(html, 'text/html');
      mobileOpen = false;
      document.querySelector('main').replaceWith(document.importNode(next.querySelector('main'), true));
      setup();
      next.querySelectorAll('script[data-code-page]').forEach(function (old) {
        var s = document.createElement('script');
        s.textContent = old.textContent;
        document.body.append(s);
        s.remove();
      });
      if (window.czOutline) window.czOutline();
      if (window.czWide) window.czWide();
      window.czFillStatusIcons();
      window.czFillSignatures();
      if (scroller) scroller.scrollTop = top;
      if (push) scrollTo(0, 0);
      (focused && focused.isConnected ? focused : document.querySelector('main')).focus({ preventScroll: true });
    });
  }
  document.addEventListener('click', function (e) {
    var a = e.target.closest('main a[href]');
    if (!a || e.defaultPrevented || e.button || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || a.target) return;
    if (!/^(tree|blob|blame)\.html\?path=/.test(a.getAttribute('href'))) return;
    e.preventDefault();
    if (a.href !== location.href) show(a.getAttribute('href'), true);
  });
  window.addEventListener('popstate', function () {
    if (/\/(tree|blob|blame)(\.html)?$/.test(location.pathname) && !location.hash) show(location.pathname.slice(1) + location.search, false);
  });
})();
