(function () {
  var wide = matchMedia('(min-width: 1280px)'), small = matchMedia('(max-width: 1023.98px)');
  var FILTER_ABOVE = 20;
  var RING = 'focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring';
  var LETTER = { function: 'f', method: 'm', struct: 'S', interface: 'I', type: 'T', constant: 'c', variable: 'v' };
  var COLOUR = { function: 'hl-nf', method: 'hl-nf', struct: 'font-semibold text-foreground', interface: 'font-semibold text-foreground', type: 'font-semibold text-foreground', constant: 'text-muted-foreground', variable: 'text-muted-foreground' };
  var state = new URLSearchParams(location.search).get('outline');
  var column = state !== null || remembered(), layout, aside, button, rows = [], current = null, jumped = null;

  var box = document.createElement('dialog');
  box.id = 'outline-box';
  box.setAttribute('aria-labelledby', 'outline-box-title');
  box.className = 'fixed inset-auto z-[86] m-0 max-w-none overflow-hidden rounded-xl border border-border-strong bg-card p-0 text-foreground shadow-2xl backdrop:bg-black/50 ' +
    'transition duration-150 starting:open:opacity-0 starting:open:-translate-y-1 motion-reduce:transition-none open:flex flex-col lg:w-[22rem] ' +
    'max-lg:inset-x-0 max-lg:bottom-0 max-lg:mx-auto max-lg:w-full max-lg:max-w-[40rem] max-lg:max-h-[75dvh] max-lg:rounded-b-none max-lg:border-b-0 max-lg:duration-200 max-lg:starting:open:opacity-100 max-lg:starting:open:translate-y-full';
  document.body.appendChild(box);

  function remembered() { return /(?:^|; )cz_outline=1/.test(document.cookie); }
  function esc(s) { return s.replace(/[&<>"]/g, function (c) { return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]; }); }
  function preview() { return document.querySelector('[data-md-preview]'); }
  function isMarkdown() { return /\.md$/.test(document.querySelector('main').dataset.path); }

  function headings() {
    var found = Array.from(preview().querySelectorAll('h1, h2, h3, h4, h5, h6'));
    var top = Math.min.apply(null, found.map(function (h) { return +h.tagName[1]; }));
    return found.map(function (h) {
      h.id = 'user-content-' + h.textContent.trim().toLowerCase().replace(/[^\w]+/g, '-');
      return { name: h.textContent.trim(), depth: h.tagName[1] - top, id: h.id };
    });
  }
  function definitions() {
    var found = [], type = null, block = null, outer = null;
    document.querySelectorAll('[data-code] tr').forEach(function (tr) {
      var line = tr.lastElementChild.textContent, m;
      function add(name, kind, depth) { found.push({ name: name, kind: kind, depth: depth || 0, id: tr.id }); }
      if (/^[)}]/.test(line)) { block = outer = null; return; }
      if ((m = /^(const|var) \($/.exec(line))) { block = m[1] === 'const' ? 'constant' : 'variable'; return; }
      if (block && (m = /^\t(\w+)/.exec(line))) { add(m[1], block); return; }
      if ((m = /^(const|var) (\w+)/.exec(line))) { add(m[2], m[1] === 'const' ? 'constant' : 'variable'); return; }
      if ((m = /^type (\w+) (\w+)/.exec(line))) {
        type = m[1];
        outer = m[2] === 'interface' ? type : null;
        add(type, m[2] === 'struct' || m[2] === 'interface' ? m[2] : 'type');
        return;
      }
      if (outer && (m = /^\t(\w+)\(/.exec(line))) { add(m[1], 'method', 1); return; }
      if ((m = /^func \(\w+ \*?(\w+)\) (\w+)/.exec(line))) {
        if (m[1] !== type) { found.push({ name: m[1], owner: true, depth: 0 }); type = m[1]; }
        add(m[2], 'method', 1);
        outer = null;
        return;
      }
      if ((m = /^(?:func|templ) (\w+)/.exec(line))) { type = null; add(m[1], 'function'); return; }
      if ((m = /^\t+(\w+) :?= func\(/.exec(line))) add(m[1], 'function', 2);
    });
    return found;
  }

  function badge(kind) {
    return '<span class="grid size-4 shrink-0 place-items-center font-mono text-[11px] ' + COLOUR[kind] + '" aria-hidden="true">' + LETTER[kind] + '</span>';
  }
  function item(e, i) {
    var pad = 'padding-left: ' + (10 + e.depth * 14) + 'px';
    if (e.owner) {
      return '<li data-owner class="pt-1"><span class="flex items-center gap-1.5 py-[3px] max-lg:py-2 pr-3 font-mono text-[12px] text-muted-foreground" style="' + pad + '" title="' + esc(e.name) + '">' +
        '<span class="size-4 shrink-0" aria-hidden="true"></span><span class="truncate">' + esc(e.name) + '</span></span></li>';
    }
    return '<li><a href="#' + e.id + '" data-outline-row="' + i + '" title="' + esc(e.name) + (e.kind ? ' · ' + e.kind : '') + '" style="' + pad + '" class="flex items-center gap-1.5 py-[3px] max-lg:py-2 pr-3 text-[12px] text-foreground/85 hover:bg-accent aria-[current]:bg-accent aria-[current]:text-foreground ' + RING + '">' +
      (e.kind ? badge(e.kind) + '<span class="truncate font-mono">' + esc(e.name) + '</span><span class="sr-only">, ' + e.kind + '</span>' : '<span class="truncate">' + esc(e.name) + '</span>') + '</a></li>';
  }
  function note(html) { return '<p role="status" class="border-b border-border bg-muted/40 px-3 py-2 text-[12px] text-muted-foreground">' + html + '</p>'; }
  function empty(html) { return '<p role="status" class="px-4 py-8 text-center text-[12.5px] text-muted-foreground">' + html + '</p>'; }
  var SPIN = '<svg class="shrink-0 animate-spin motion-reduce:animate-none" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" aria-hidden="true"><path d="M21 12a9 9 0 11-6.2-8.6"></path></svg>';

  function fill(host, inBox) {
    var body = '';
    rows = isMarkdown() ? headings() : definitions();
    if (state === 'partly') body += note('Part of this file couldn’t be read, so names may be missing.');
    if (state === 'cut') body += note('Showing the first 1,000 names.');
    if (state === 'loading') body = empty('<span class="flex items-center justify-center gap-2">' + SPIN + 'Reading the file…</span>');
    else if (state === 'none' || !rows.length) body = empty('Nothing to list. This file defines no functions, types or other names.');
    else if (state === 'large') body = empty('This file is too large for an outline. The limit is 512 KB.');
    else if (state === 'skipped') body = empty('This file couldn’t be read for an outline.');
    else if (state === 'busy') body = empty('The server is busy. <button type="button" class="font-medium text-foreground underline underline-offset-2">Try again</button>');
    else if (state === 'error' || state === 'limited') body = '<p role="alert" class="m-3 rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">' + (state === 'limited' ? 'You’ve reached the limit for one person. Wait a minute first.' : 'That didn’t reach the server.') + ' <button type="button" class="font-medium underline underline-offset-2">Try again</button></p>';
    else {
      if (rows.filter(function (r) { return !r.owner; }).length > FILTER_ABOVE) {
        body = '<div class="px-2 py-1.5 border-b border-border shrink-0"><input data-outline-filter type="search" placeholder="Filter outline…" aria-label="Filter outline" class="w-full h-7 max-lg:h-9 px-2 text-[12px] max-lg:text-base bg-field border border-input rounded-xs placeholder:text-muted-foreground focus:outline-hidden focus:border-ring"/></div>' + body;
      }
      body += '<ul class="relative min-h-0 flex-1 overflow-y-auto py-1 in-[dialog]:overscroll-contain">' + rows.map(item).join('') + '</ul>' +
        '<p data-outline-empty hidden role="status" class="px-4 py-6 text-center text-[12.5px] text-muted-foreground">No name matches.</p>';
    }
    host.innerHTML = '<header class="' + (inBox ? 'min-h-11 pl-4 pr-2' : 'px-3 py-2 bg-muted/40') + ' border-b border-border flex items-center gap-2 shrink-0">' +
      '<h2' + (inBox ? ' id="outline-box-title"' : '') + ' class="' + (inBox ? 'text-[13px] font-semibold' : 'text-[12px] font-medium') + '">Outline</h2>' +
      (inBox
        ? '<button type="button" data-outline-close aria-label="Close" class="ml-auto grid size-8 max-lg:size-10 shrink-0 place-items-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground ' + RING + '"><svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M18 6L6 18M6 6l12 12"></path></svg></button>'
        : '<button type="button" data-outline-close title="Hide outline" aria-label="Hide outline" class="ml-auto h-6 w-6 grid place-items-center rounded-sm hover:bg-muted text-muted-foreground"><svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false"><rect width="18" height="18" x="3" y="3" rx="2"></rect><path d="M15 3v18"></path><path d="m8 9 3 3-3 3"></path></svg></button>') +
      '</header>' + body;
    current = null;
    mark();
    var field = host.querySelector('[data-outline-filter]');
    if (!field) return;
    field.addEventListener('input', function () { filter(host, field.value); });
    if (state === 'filter') { field.value = 'tree'; filter(host, 'tree'); }
  }
  function filter(host, typed) {
    var q = typed.trim().toLowerCase(), any = false, items = Array.from(host.querySelectorAll('li'));
    items.forEach(function (li, i) { li.hidden = rows[i].owner || rows[i].name.toLowerCase().indexOf(q) < 0; any = any || !li.hidden; });
    items.forEach(function (li, i) {
      if (li.hidden) return;
      for (var depth = rows[i].depth, j = i - 1; j >= 0 && depth > 0; j--) if (rows[j].depth < depth) { items[j].hidden = false; depth = rows[j].depth; }
    });
    if (!q) items.forEach(function (li) { li.hidden = false; });
    host.querySelector('[data-outline-empty]').hidden = any || !q;
  }

  function mark() {
    var host = box.open ? box : aside, list = host && !host.hidden && host.querySelector('ul');
    if (!list) return;
    var line = jumped === null ? 90 : innerHeight / 2 + 20, at = -1;
    rows.forEach(function (r, i) {
      var el = !r.owner && document.getElementById(r.id);
      if (el && el.offsetParent && el.getBoundingClientRect().top <= line) at = i;
    });
    if (jumped !== null) at = jumped;
    var next = at < 0 ? null : list.querySelector('[data-outline-row="' + at + '"]');
    if (next === current) return;
    if (current) current.removeAttribute('aria-current');
    current = next;
    if (!next) return;
    next.setAttribute('aria-current', 'location');
    var top = next.offsetTop, bottom = top + next.offsetHeight;
    if (top < list.scrollTop) list.scrollTop = top - 40;
    else if (bottom > list.scrollTop + list.clientHeight) list.scrollTop = bottom - list.clientHeight + 40;
  }

  function columns() {
    var on = wide.matches && column && !button.hidden, tree = !layout.classList.contains('grid-cols-1') || layout.classList.contains('md:grid-cols-[260px_1fr]');
    aside.hidden = !on;
    layout.style.gridTemplateColumns = on ? (tree ? '260px minmax(0, 1fr) 260px' : 'minmax(0, 1fr) 260px') : '';
    button.setAttribute('aria-expanded', String(on || box.open));
  }
  function show(focus) {
    if (wide.matches) {
      column = true;
      document.cookie = 'cz_outline=1; path=/; SameSite=Lax';
      columns();
      fill(aside);
      if (focus) enter(aside);
      return;
    }
    fill(box, true);
    if (small.matches) box.showModal(); else box.show();
    place();
    mark();
    button.setAttribute('aria-expanded', 'true');
    enter(box);
  }
  function hide() {
    if (box.open) { box.close(); return; }
    column = false;
    document.cookie = 'cz_outline=0; path=/; SameSite=Lax';
    var inside = aside.contains(document.activeElement);
    columns();
    if (inside) button.focus();
  }
  function shown() { return box.open || !aside.hidden; }
  function enter(host) {
    var to = host.querySelector('[aria-current]') || host.querySelector('[data-outline-row]') || host.querySelector('[data-outline-close]');
    to.focus({ preventScroll: true });
  }
  function place() {
    box.style.cssText = '';
    if (small.matches) return;
    var r = button.getBoundingClientRect(), top = Math.max(8, r.bottom + 8);
    box.style.maxHeight = Math.max(200, innerHeight - top - 8) + 'px';
    box.style.top = top + 'px';
    box.style.left = Math.max(8, r.right - box.offsetWidth) + 'px';
  }

  window.czOutline = function () {
    if (box.open) box.close();
    layout = document.querySelector('[data-tree-layout]');
    button = document.querySelector('[data-outline-open]');
    aside = document.createElement('aside');
    aside.setAttribute('aria-label', 'Outline');
    aside.className = 'rounded-md border border-border bg-card sticky top-4 self-start max-h-[calc(100vh-5rem)] overflow-hidden flex flex-col';
    aside.hidden = true;
    if (!layout || !button) return;
    layout.append(aside);
    button.hidden = !/\.(go|templ|md)$/.test(document.querySelector('main').dataset.path);
    jumped = null;
    columns();
    if (!aside.hidden) fill(aside);
    new MutationObserver(columns).observe(layout, { attributes: true, attributeFilter: ['class'] });
  };

  document.addEventListener('click', function (e) {
    if (e.target.closest('[data-outline-open]')) { if (shown()) hide(); else show(true); return; }
    if (e.target.closest('[data-outline-close]') || (e.target === box && small.matches)) { hide(); return; }
    var row = e.target.closest('[data-outline-row]');
    if (!row) return;
    e.preventDefault();
    var i = +row.dataset.outlineRow, target = document.getElementById(rows[i].id);
    if (box.open) box.close();
    if (isMarkdown() && preview().hidden) document.querySelector('[data-md-view="preview"]').click();
    location.hash = rows[i].id;
    if (target.tagName === 'TR') target.scrollIntoView({ block: 'center' });
    if (row.isConnected && row.offsetParent) row.focus({ preventScroll: true });
    jumped = i;
    mark();
  });
  document.addEventListener('pointerdown', function (e) { if (box.open && !small.matches && !box.contains(e.target) && !e.target.closest('[data-outline-open], #mock-sheet')) box.close(); });
  box.addEventListener('close', function () { button.setAttribute('aria-expanded', 'false'); if (button.isConnected) button.focus({ preventScroll: true }); });
  document.addEventListener('keydown', function (e) {
    var host = box.open ? box : aside, typing = /^(INPUT|TEXTAREA|SELECT)$/.test(e.target.tagName) || e.target.isContentEditable;
    if (e.metaKey || e.ctrlKey || e.altKey || !button) return;
    if (e.key === 'o' && !typing && !button.hidden && (box.open || !document.querySelector('dialog[open]')) && document.documentElement.dataset.shortcuts !== 'off') {
      e.preventDefault();
      if (shown()) hide(); else show(true);
      return;
    }
    if (!host || !host.contains(e.target)) return;
    if (e.key === 'Escape') { if (box.open) box.close(); else document.getElementById('main-content').focus({ preventScroll: true }); e.preventDefault(); return; }
    var links = Array.from(host.querySelectorAll('[data-outline-row]')).filter(function (a) { return a.offsetParent; }), at = links.indexOf(document.activeElement);
    if (e.key === 'Enter' && typing && links[0]) { e.preventDefault(); links[0].click(); return; }
    var to = { ArrowDown: at + 1, ArrowUp: at - 1, Home: typing ? undefined : 0, End: typing ? undefined : links.length - 1 }[e.key];
    if (to === undefined || !links.length) return;
    e.preventDefault();
    if (to < 0 && host.querySelector('[data-outline-filter]')) { host.querySelector('[data-outline-filter]').focus(); return; }
    links[Math.max(0, Math.min(links.length - 1, to))].focus();
  });
  ['wheel', 'touchmove', 'keydown'].forEach(function (type) { addEventListener(type, function (e) { if (!e.target.closest || !e.target.closest('aside, dialog')) jumped = null; }, { passive: true }); });
  addEventListener('scroll', function () { if (button) mark(); if (box.open) place(); }, { passive: true });
  addEventListener('resize', function () { if (box.open) place(); });
  wide.addEventListener('change', function () { if (!layout) return; if (box.open) box.close(); columns(); if (!aside.hidden) fill(aside); });
  addEventListener('load', function () {
    window.czOutline();
    if (state !== null && !wide.matches) show();
  });
})();
