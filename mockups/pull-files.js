(function () {
  var hash = new URLSearchParams(location.hash.slice(1));
  var many = hash.get('files') === 'many';
  var sections = Array.prototype.slice.call(document.querySelectorAll('.diff-file'));
  var KIND = { A: ['Added', 'text-success', '<path d="M12 8v8M8 12h8"></path>'], M: ['Modified', 'text-muted-foreground', '<circle cx="12" cy="12" r="1.5" fill="currentColor"></circle>'], D: ['Deleted', 'text-destructive', '<path d="M8 12h8"></path>'], U: ['No longer changed', 'text-muted-foreground', '<path d="M10 8l-3 3 3 3M7 11h6a3 3 0 010 6h-1"></path>'], R: ['Renamed', 'text-muted-foreground', '<path d="M8 12h8M13 8.5l3.5 3.5-3.5 3.5"></path>'] };
  var since = czCompare.files || czSince.files, narrow = !!czCompare.files || czSince.show === 'changed';
  var files = [
    { path: 'docs/api-reference.md', kind: 'M', add: 9, del: 0 },
    { path: 'internal/db/migrations/0042_access_token_scopes.sql', kind: 'A', add: 12, del: 0 },
    { path: 'internal/middleware/auth.go', kind: 'M', add: 14, del: 5, conflict: true },
    { path: 'internal/store/token_store.go', kind: 'M', add: 6, del: 0 },
  ];
  files.forEach(function (f) { f.since = f.path in since; });
  files.forEach(function (f, i) { f.conflict = f.conflict && !czCompare.old && 'conflicts' in document.documentElement.dataset; f.id = sections[i].id; f.state = sections[i].dataset.viewState; });
  if (many) {
    var NAMES = ['access', 'branch', 'comment', 'commit', 'issue', 'label', 'org', 'package', 'project', 'pull', 'release', 'review', 'secret', 'team', 'user', 'webhook'];
    [['internal/handler', '_handler.go'], ['internal/model', '.go'], ['internal/service', '_service.go'], ['internal/service', '_service_test.go'], ['internal/store', '_store.go'], ['internal/view/pages', '_list.templ'], ['internal/view/fragments', '_row.templ'], ['cmd/server/frontend/static', '.js']].forEach(function (d, i) {
      NAMES.forEach(function (n, j) {
        if (files.length === 128) return;
        var k = i * 16 + j;
        files.push({ path: d[0] + '/' + n + d[1], kind: k % 17 === 5 ? 'D' : k % 11 === 3 ? 'A' : k % 23 === 7 ? 'R' : 'M', add: k % 17 === 5 ? 0 : (k * 7) % 40 + 1, del: k % 11 === 3 ? 0 : (k * 5) % 19, since: !czCompare.files && k % 4 === 1 && k % 17 !== 5, state: k % 4 === 1 ? 'changed' : k % 3 === 0 ? 'viewed' : 'unmarked' });
      });
    });
    files.sort(function (a, b) { return a.path < b.path ? -1 : 1; });
  }
  function sum(key) { return files.reduce(function (n, f) { return n + f[key]; }, 0).toLocaleString('en'); }
  var changed = files.filter(function (f) { return f.since; }).length;
  function text(key, value) { document.querySelectorAll('[data-files=' + key + ']').forEach(function (el) { el.textContent = value; }); }
  text('total', files.length);
  text('add', '+' + sum('add'));
  text('del', '−' + sum('del'));
  text('changed', (czCompare.files ? Object.keys(czSince.files).length + (czSince.every ? 1 : 0) : changed) + ' changed');
  text('since', changed);
  var listed = files;
  if (narrow) {
    if (czSince.gone) {
      files.push(Object.assign(czSince.gone, { id: 'diff-4', state: 'unmarked' }));
      if (!czCompare.files) {
        text('changed', changed + 1 + ' changed');
        text('since', ++changed);
      }
    }
    files.forEach(function (f) { if (f.path in since) { f.add = since[f.path][0]; f.del = since[f.path][1]; } });
    listed = files.filter(function (f) { return f.since; });
    [['total', listed.length], ['add', '+' + listed.reduce(function (n, f) { return n + f.add; }, 0)], ['del', '−' + listed.reduce(function (n, f) { return n + f.del; }, 0)]].forEach(function (t) {
      document.querySelector('#diff-files-outline [data-files=' + t[0] + ']').textContent = t[1];
    });
  } else if (czSince.every) {
    text('changed', changed + 1 + ' changed');
    text('since', changed + 1);
  }

  function mark(f) {
    var k = KIND[f.kind];
    function on(state) { return f.state === state ? '' : ' hidden'; }
    return '<span class="view-mark grid h-4 w-3.5 shrink-0 place-items-center"><svg class="vm-file ' + k[1] + (f.state === 'viewed' ? ' hidden' : '') + '" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" role="img" aria-label="' + k[0] + '"><rect x="3" y="3" width="18" height="18" rx="4"></rect>' + k[2] + '</svg>' +
      '<svg class="vm-viewed text-muted-foreground' + on('viewed') + '" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" role="img" aria-label="Viewed"><path d="M20 6L9 17l-5-5"></path></svg></span>';
  }
  function signs(f) {
    return '<span class="vm-changed size-1.5 shrink-0 rounded-full bg-blue-600 dark:bg-blue-400' + (f.state === 'changed' ? '' : ' hidden') + '" title="Changed since you viewed it"><span class="sr-only">Changed since you viewed it</span></span>' +
      (f.conflict ? '<span class="shrink-0 text-destructive" title="Conflicts with the base branch"><svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M12 9v4M12 17h.01"></path><path d="M10.3 3.9L1.8 18a2 2 0 001.7 3h17a2 2 0 001.7-3L13.7 3.9a2 2 0 00-3.4 0z"></path></svg><span class="sr-only">Conflicts with the base branch</span></span>' : '');
  }
  function row(f, depth) {
    var cut = f.path.lastIndexOf('/');
    var flat = depth === undefined;
    var name = '<span class="flex min-w-0 items-center gap-1.5"><span data-name class="truncate text-[13px] font-medium text-foreground">' + f.path.slice(cut + 1) + '</span>' + signs(f) + '<span data-badge-slot class="ml-auto flex shrink-0"></span></span>';
    return '<li data-path="' + f.path + '"' + (f.since ? ' data-since' : '') + '><a ' + (f.id ? 'href="#' + f.id + '"' : 'href="#" data-no-diff') + ' title="' + f.path + '" data-view="' + f.state + '" class="group/file flex gap-2 rounded-md px-2 hover:bg-accent focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring data-[view=viewed]:[&_[data-name]]:text-foreground/65 ' + (flat ? 'py-2' : 'py-1') + '"' + (flat ? '' : ' style="padding-left:' + (8 + depth * 14) + 'px"') + '>' + mark(f) +
      '<span class="min-w-0 flex-1 leading-4">' + name + (flat ? '<span class="mt-0.5 flex items-center gap-2 text-[11px] text-muted-foreground"><span class="min-w-0 flex-1 truncate text-left font-mono [direction:rtl]"><bdi>' + f.path.slice(0, cut) + '/</bdi></span><span class="shrink-0 font-mono text-[11px]">' + (f.add ? '<span class="text-success">+' + f.add + '</span>' : '') + (f.del ? ' <span class="text-destructive">−' + f.del + '</span>' : '') + '</span></span>' : '') + '</span></a></li>';
  }
  function tree(list, base, depth) {
    var folders = {}, out = '';
    list.forEach(function (f) {
      var rest = f.path.slice(base.length);
      var at = rest.indexOf('/');
      if (at >= 0) (folders[rest.slice(0, at)] = folders[rest.slice(0, at)] || []).push(f);
    });
    Object.keys(folders).sort().forEach(function (name) {
      var inside = folders[name], full = name;
      for (;;) {
        var next = inside.map(function (f) { return f.path.slice((base + full + '/').length).split('/'); });
        if (next.some(function (p) { return p.length < 2 || p[0] !== next[0][0]; })) break;
        full += '/' + next[0][0];
      }
      out += '<li data-open="true"><button type="button" class="diff-tree-folder flex w-full items-center gap-2 rounded-md py-1 pr-2 font-mono text-[11px] text-muted-foreground hover:bg-accent hover:text-foreground" style="padding-left:' + (8 + depth * 14) + 'px"><span class="grid w-3.5 shrink-0 place-items-center"><svg class="diff-tree-caret transition-transform" width="10" height="10" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" aria-hidden="true"><polyline points="6 9 12 15 18 9"></polyline></svg></span><svg class="-mr-0.5 shrink-0" width="13" height="13" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M22 19a2 2 0 01-2 2H4a2 2 0 01-2-2V5a2 2 0 012-2h5l2 3h9a2 2 0 012 2z"></path></svg><span class="truncate">' + full + '/</span></button><ul class="relative before:absolute before:inset-y-0 before:left-(--guide) before:w-px before:bg-border" style="--guide:' + (14.5 + depth * 14) + 'px">' + tree(inside, base + full + '/', depth + 1) + '</ul></li>';
    });
    list.forEach(function (f) { if (f.path.slice(base.length).indexOf('/') < 0) out += row(f, depth); });
    return out;
  }
  var lists = [document.getElementById('diff-files-list'), document.getElementById('diff-files-tree')];
  lists[0].innerHTML = files.map(function (f) { return row(f); }).join('');
  lists[1].innerHTML = tree(files, '', 0);

  var only = document.getElementById('diff-files-since');
  var search = document.getElementById('diff-files-search');
  var none = document.getElementById('diff-files-none');
  search.parentElement.hidden = files.length <= 10;
  function on() { return 'on' in only.dataset; }
  function filter() {
    var q = search.value.trim().toLowerCase(), left = 0;
    lists.forEach(function (ul) {
      left = 0;
      ul.querySelectorAll('li[data-path]').forEach(function (li) {
        li.hidden = (on() && !('since' in li.dataset)) || li.dataset.path.toLowerCase().indexOf(q) < 0;
        if (!li.hidden) left++;
      });
      ul.querySelectorAll('li[data-open]').forEach(function (li) { li.hidden = !li.querySelector('li[data-path]:not([hidden])'); });
    });
    none.hidden = left > 0;
  }
  function setOnly(next) {
    if (czCompare.files) next = true;
    if (next === on()) return;
    only.toggleAttribute('data-on', next);
    only.dataset.show = next ? 'all' : 'changed';
    var choice = document.getElementById('diff-since-switch');
    choice.hidden = !next;
    choice.querySelectorAll('a').forEach(function (a) { if (a.dataset.show === czSince.show) a.setAttribute('aria-current', 'true'); });
    document.getElementById('diff-since-strip').hidden = !next || czSince.show !== 'changed';
    filter();
    document.dispatchEvent(new Event('files:filter'));
  }
  search.addEventListener('input', filter);
  document.addEventListener('click', function (e) {
    if (!e.target.closest('[data-no-diff]')) return;
    e.preventDefault();
    czToast('Mock: this file has no diff here');
  });

  window.czPullFiles = {
    many: many,
    narrow: narrow,
    setOnly: setOnly,
    total: function () { return on() ? changed : files.length; },
    count: narrow ? listed.filter(function (f) { return f.kind !== 'U'; }).length : files.length,
    listed: function (section) { return !narrow || listed.some(function (f) { return f.id === section.id; }); },
    viewed: files.filter(function (f) { return !f.id && f.state === 'viewed'; }).length,
    shows: function (section) { return !on() || files.some(function (f) { return f.id === section.id && f.since; }); },
  };
})();
