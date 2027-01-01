// Draws window.czDiff = { files, stats, panel, toolbar } into #diff-page. A file's text holds every line, the hidden ones
// too, so its expanders reveal real text. The app renders all of this on the server.
(function () {
  var data = window.czDiff, mount = document.getElementById('diff-page');
  var state = {};
  location.hash.slice(1).split('&').forEach(function (p) { var kv = p.split('='); if (kv[1]) state[kv[0]] = kv[1]; });
  var bare = data.toolbar === false;
  var STEP = 20, LARGE = 400;
  var viewed = {}, nav = { layout: state.panel === 'tree' ? 'tree' : 'list', active: 0 };

  function esc(s) { return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/"/g, '&quot;'); }
  function svg(size, body, cls, width) { return '<svg class="' + (cls || '') + '" width="' + size + '" height="' + size + '" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="' + (width || 1.75) + '" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' + body + '</svg>'; }
  function num(n) { return n.toLocaleString('en'); }
  function el(id) { return document.getElementById(id); }

  var WORDS = /(\/\/.*$|--.*$|"[^"]*"|`[^`]*`)|\b(func|if|return|package|import|type|struct|for|range|var|const|ALTER|TABLE|ADD|COLUMN|CREATE|INDEX|ON|NOT|NULL|DEFAULT)\b|\b(nil|true|false|FALSE)\b/g;
  function paint(path, text) {
    if (!/\.(go|sql)$/.test(path)) return esc(text);
    return esc(text).replace(/&quot;/g, '"').replace(WORDS, function (m, quoted, word) {
      var kind = quoted ? (quoted[0] === '"' || quoted[0] === '`' ? 'hl-s' : 'hl-c1') : word ? 'hl-k' : 'hl-kc';
      return '<span class="' + kind + '">' + m + '</span>';
    });
  }

  data.files.forEach(function (f, i) {
    f.i = i;
    f.add = f.add || 0; f.del = f.del || 0;
    if (!f.text) return;
    var oldN = 1, newN = 1, add = 0, del = 0;
    f.lines = f.text.replace(/^\n/, '').replace(/\n$/, '').split('\n').map(function (l) {
      var type = l[0] === '+' ? 'add' : l[0] === '-' ? 'del' : 'ctx';
      if (type === 'add') add++;
      if (type === 'del') del++;
      return { type: type, text: l.slice(1), old: type === 'add' ? 0 : oldN++, now: type === 'del' ? 0 : newN++ };
    });
    if (!f.add && !f.del) { f.add = add; f.del = del; }
    f.lines.forEach(function (l, at) {
      if (l.type === 'ctx') return;
      for (var j = Math.max(0, at - 3); j <= Math.min(f.lines.length - 1, at + 3); j++) f.lines[j].shown = true;
    });
    f.lines.forEach(function (l, at) { if (l.shown && at && !f.lines[at - 1].shown) l.starts = true; });
    if (f.lines[0].shown) f.lines[0].starts = true;
    for (var at = 0; at < f.lines.length; at++) {
      var dels = [], adds = [];
      while (f.lines[at] && f.lines[at].type === 'del') dels.push(f.lines[at++]);
      while (f.lines[at] && f.lines[at].type === 'add') adds.push(f.lines[at++]);
      for (var k = 0; k < Math.min(dels.length, adds.length); k++) dels[k].ws = adds[k].ws = dels[k].text.trim() === adds[k].text.trim();
    }
    if (state.expanded && i === 0) f.lines.forEach(function (l) { l.shown = true; });
  });

  function hunkHeader(f, at) {
    var end = at, old = 0, now = 0;
    while (f.lines[end] && f.lines[end].shown && (end === at || !f.lines[end].starts)) { if (f.lines[end].type !== 'add') old++; if (f.lines[end].type !== 'del') now++; end++; }
    var first = f.lines[at];
    return '@@ -' + (first.old || 0) + ',' + old + ' +' + (first.now || 0) + ',' + now + ' @@' + (f.scope && at > 3 ? ' ' + esc(f.scope) : '');
  }

  var CHEVRON = { up: '<path d="M18 15l-6-6-6 6"></path>', down: '<path d="M6 9l6 6 6-6"></path>', all: '<path d="M7 9l5-5 5 5"></path><path d="M7 15l5 5 5-5"></path>' };
  function expander(f, from, to, split, header) {
    var n = to - from + 1, top = from === 0, bottom = to === f.lines.length - 1;
    function button(dir, label, width, text) {
      return '<button type="button" data-expand="' + dir + '" data-from="' + from + '" data-to="' + to + '" aria-label="' + label + '" title="' + label + '" class="h-6 shrink-0 inline-flex items-center hover:bg-primary/15 hover:text-primary focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring focus-visible:-outline-offset-2">' +
        (width ? '<span class="grid place-items-center h-6 ' + width + '">' + svg(14, CHEVRON[dir], '', 2) + '</span>' : '') + (text ? '<span class="px-3 max-sm:px-2 font-medium" aria-hidden="true">' + text + '</span>' : '') + '</button>';
    }
    var noun = n === 1 ? 'line' : 'lines', out;
    if (n <= STEP) out = button('all', 'Show ' + n + ' hidden ' + noun, split ? 'w-14' : 'w-24 max-sm:w-12', n + ' hidden ' + noun);
    else {
      var both = !top && !bottom, width = split ? (both ? 'w-7' : 'w-14') : both ? 'w-12 max-sm:w-6' : 'w-24 max-sm:w-12';
      out = (top ? '' : button('down', 'Show 20 more lines below', width)) + (bottom ? '' : button('up', 'Show 20 more lines above', width)) + button('all', 'Show all ' + n + ' lines', '', 'Show all ' + n + ' lines');
    }
    return '<tr class="diff-expander"><td colspan="' + (split ? 4 : 3) + '" class="bg-primary/5 border-y border-border p-0 align-middle"><div class="flex max-sm:flex-wrap items-center min-w-0 text-muted-foreground">' + out +
      (header ? '<span class="diff-expander-header px-3 max-sm:px-2 sm:truncate max-sm:py-0.5 max-sm:[overflow-wrap:anywhere] select-none">' + header + '</span>' : '') + '</div></td></tr>';
  }

  var NUM = 'text-right pr-2 text-muted-foreground select-none border-r border-border py-0.5 align-top';
  function code(f, l) {
    var html = paint(f.path, l.text), plain = html.indexOf('<span') < 0, sign = l.type === 'add' ? '+' : l.type === 'del' ? '-' : ' ';
    var color = l.type === 'add' ? 'text-success' : l.type === 'del' ? 'text-destructive' : '';
    return { cls: plain ? color || 'text-foreground/85' : '', html: (plain || sign === ' ' ? sign : '<span class="' + color + '">' + sign + '</span>') + html };
  }
  function splitCell(f, l, n, right) {
    if (!l) return '<td class="w-12 bg-muted/30 border-r border-border"></td><td class="px-3 py-0.5 bg-muted/30' + (right ? ' border-l border-border' : '') + '"></td>';
    var c = code(f, l);
    return '<td class="relative w-12 ' + NUM + '">' + n + '</td><td class="diff-code pl-3 pr-4 py-0.5 whitespace-pre overflow-hidden ' + (right ? 'border-l border-border ' : '') + (l.type === 'ctx' ? '' : 'bg-diff-' + l.type) + ' ' + c.cls + '">' + c.html + '</td>';
  }
  function rows(f, split) {
    var out = '', lines = f.lines, dels = [], adds = [];
    function flush() {
      for (var j = 0; j < Math.max(dels.length, adds.length); j++) out += '<tr class="' + (dels[j] && adds[j] && dels[j].ws ? 'ws-only' : '') + '">' + splitCell(f, dels[j], dels[j] && dels[j].old, false) + splitCell(f, adds[j], adds[j] && adds[j].now, true) + '</tr>';
      dels = []; adds = [];
    }
    for (var at = 0; at < lines.length; at++) {
      if (!lines[at].shown) {
        flush();
        var to = at;
        while (to + 1 < lines.length && !lines[to + 1].shown) to++;
        out += expander(f, at, to, split, lines[to + 1] && lines[to + 1].starts ? hunkHeader(f, to + 1) : '');
        at = to;
        continue;
      }
      var l = lines[at];
      if (at === 0 && l.starts) out += '<tr><td colspan="' + (split ? 4 : 3) + '" class="bg-primary/5 text-muted-foreground px-4 py-1 select-none border-y border-border">' + hunkHeader(f, 0) + '</td></tr>';
      if (!split) {
        var c = code(f, l);
        out += '<tr class="group diff-line ' + (l.ws ? 'ws-only ' : '') + (l.type === 'ctx' ? '' : 'bg-diff-' + l.type) + '"><td class="relative w-12 min-w-12 ' + NUM + ' max-sm:w-0 max-sm:min-w-0 max-sm:p-0 max-sm:border-r-0"><span class="max-sm:hidden">' + (l.old || '') + '</span></td><td class="w-12 min-w-12 ' + NUM + '">' + (l.now || '') + '</td><td class="diff-code pl-3 pr-4 py-0.5 whitespace-pre ' + c.cls + '">' + c.html + '</td></tr>';
      } else if (l.type === 'del') dels.push(l);
      else if (l.type === 'add') adds.push(l);
      else { flush(); out += '<tr>' + splitCell(f, l, l.old, false) + splitCell(f, l, l.now, true) + '</tr>'; }
    }
    flush();
    return out;
  }
  function unified(f) {
    return '<div class="hl overflow-x-auto focus-visible:-outline-offset-2" tabindex="0" role="region" aria-label="Changes to ' + esc(f.path) + '"><table class="w-full border-collapse text-xs font-mono"><tbody>' + rows(f, false) + '</tbody></table></div>';
  }
  function body(f) {
    if (!f.lines) return '<p class="px-4 py-3 text-sm text-muted-foreground">' + (f.kind === 'R' ? 'No lines changed.' : 'Binary file not shown.') + '</p>';
    if (bare) return unified(f);
    if (f.kind === 'A' || f.kind === 'D') return unified(f);
    return '<div class="diff-unified">' + unified(f) + '</div><div class="diff-split"><div class="hl split-scroll overflow-x-auto"><div class="split-track font-mono text-xs"><table class="w-full table-fixed border-collapse text-xs font-mono"><colgroup><col class="w-14"/><col/><col class="w-14"/><col/></colgroup><tbody>' + rows(f, true) + '</tbody></table></div></div></div>';
  }
  function counts(add, del, cls) {
    return (add ? '<span class="text-success ' + (cls || '') + '">+' + num(add) + '</span>' : '') + (add && del ? ' ' : '') + (del ? '<span class="text-destructive ' + (cls === undefined ? 'ml-1' : cls) + '">−' + num(del) + '</span>' : '');
  }
  function name(f) { return f.from ? f.from + ' → ' + f.path : f.path; }

  function isLarge(f) { return f.add + f.del > LARGE && !window.czDiffMark(f.mark); }
  function startsClosed(f) { return isLarge(f) || !!window.czDiffMark(f.mark); }

  function card(f) {
    return '<section id="diff-' + f.i + '" data-path="' + esc(f.path) + '" class="diff-file border border-border bg-card rounded-md overflow-hidden scroll-mt-16">' +
      '<header class="diff-file-header px-3 py-2 border-b border-border bg-muted/40 flex items-center gap-2 max-sm:flex-wrap max-sm:gap-y-1.5 text-[12.5px] cursor-pointer select-none">' +
      '<button type="button" class="diff-file-toggle flex items-center gap-2 min-w-0 max-sm:w-full text-left rounded-sm focus-visible:outline-solid focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring" aria-expanded="true">' +
      svg(11, '<polyline points="6 9 12 15 18 9"></polyline>', 'diff-file-caret shrink-0 text-muted-foreground transition-transform', 2.5) +
      '<span data-name title="' + esc(name(f)) + '" class="diff-file-path font-mono font-medium truncate min-w-0 [direction:rtl]"><bdi>' + esc(name(f)) + '</bdi></span></button>' +
      window.czDiffMark(f.mark) +
      (isLarge(f) ? '<span class="shrink-0 text-[12px] text-muted-foreground">Large diff<span class="max-sm:hidden"> · ' + num(f.add + f.del) + ' lines</span></span>' : '') +
      '<span data-changed hidden class="shrink-0 inline-flex items-center whitespace-nowrap h-[22px] px-2 rounded-full border text-xs font-medium bg-blue-500/15 text-blue-700 dark:text-blue-400 border-blue-500/30 max-sm:size-2 max-sm:p-0 max-sm:border-0 max-sm:bg-blue-600 [[hidden]]:hidden"><span class="max-sm:sr-only">Changed since you viewed</span></span>' +
      '<span class="ml-auto font-mono text-xs shrink-0">' + counts(f.add, f.del) + '</span>' +
      (f.kind === 'D' ? '' : '<a href="blob.html" class="text-[12px] text-muted-foreground hover:text-foreground shrink-0">View file →</a>') +
      '<label class="inline-flex items-center gap-1.5 h-7 px-2 rounded-md border border-input bg-card text-[12px] text-muted-foreground cursor-pointer shrink-0 hover:bg-accent has-checked:border-success/40 has-checked:bg-success/15 has-checked:font-medium has-checked:text-success"><input type="checkbox" class="diff-viewed-box h-3.5 w-3.5 accent-success"/>Viewed</label>' +
      '</header><div class="diff-file-body">' + body(f) + '</div></section>';
  }

  var KIND = {
    A: ['Added', 'text-success', '<path d="M12 8v8M8 12h8"></path>'], D: ['Deleted', 'text-destructive', '<path d="M8 12h8"></path>'],
    R: ['Renamed', 'text-muted-foreground', '<path d="M8 12h8M13 8.5l3.5 3.5-3.5 3.5"></path>'], M: ['Modified', 'text-muted-foreground', '<circle cx="12" cy="12" r="1.5" fill="currentColor"></circle>'],
  };
  function row(f, depth) {
    var k = KIND[f.kind || 'M'], cut = f.path.lastIndexOf('/') + 1, flat = depth < 0;
    return '<li data-path="' + esc(f.path) + '"><a href="#diff-' + f.i + '" title="' + esc(name(f)) + '" class="group/file flex gap-2 rounded-md px-2 ' + (flat ? 'py-2' : 'py-1') + ' hover:bg-accent aria-[current=true]:bg-accent focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring data-[view=viewed]:[&_[data-name]]:text-foreground/65"' + (flat ? '' : ' style="padding-left:' + (8 + depth * 14) + 'px"') + '>' +
      '<span class="grid h-4 w-3.5 shrink-0 place-items-center">' + svg(14, '<rect x="3" y="3" width="18" height="18" rx="4"></rect>' + k[2], 'group-data-[view=viewed]/file:hidden ' + k[1], 2) + svg(13, '<path d="M20 6L9 17l-5-5"></path>', 'hidden group-data-[view=viewed]/file:block text-muted-foreground', 2.5) + '<span class="sr-only">' + k[0] + '</span></span>' +
      '<span class="min-w-0 flex-1 leading-4"><span class="flex min-w-0 items-center gap-1.5"><span data-name class="truncate text-[13px] font-medium text-foreground">' + esc(f.path.slice(cut)) + '</span><span class="hidden group-data-[view=changed]/file:block size-1.5 shrink-0 rounded-full bg-blue-600 dark:bg-blue-400" title="Changed since you viewed it"></span></span>' +
      (flat ? '<span class="mt-0.5 flex items-center gap-2 text-[11px] text-muted-foreground"><span class="min-w-0 flex-1 truncate text-left font-mono [direction:rtl]"><bdi>' + esc(f.path.slice(0, cut)) + '</bdi></span><span class="shrink-0 font-mono">' + counts(f.add, f.del, '') + '</span></span>' : '') + '</span></a></li>';
  }
  function tree(list, base, depth) {
    var folders = {}, out = '';
    list.forEach(function (f) { var rest = f.path.slice(base.length), cut = rest.indexOf('/'); if (cut > 0) (folders[rest.slice(0, cut)] = folders[rest.slice(0, cut)] || []).push(f); });
    Object.keys(folders).sort().forEach(function (first) {
      var inside = folders[first], full = first;
      for (;;) {
        var next = inside.map(function (f) { return f.path.slice((base + full + '/').length).split('/'); });
        if (next.some(function (p) { return p.length < 2 || p[0] !== next[0][0]; })) break;
        full += '/' + next[0][0];
      }
      out += '<li data-folder><button type="button" aria-expanded="true" class="diff-tree-folder group/folder flex w-full items-center gap-2 rounded-md py-1 pr-2 font-mono text-[11px] text-muted-foreground hover:bg-accent hover:text-foreground focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring" style="padding-left:' + (8 + depth * 14) + 'px"><span class="grid w-3.5 shrink-0 place-items-center">' + svg(10, '<polyline points="6 9 12 15 18 9"></polyline>', '-rotate-90 group-aria-expanded/folder:rotate-0 transition-transform', 2.5) +
        '</span><svg class="-mr-0.5 shrink-0" width="13" height="13" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M22 19a2 2 0 01-2 2H4a2 2 0 01-2-2V5a2 2 0 012-2h5l2 3h9a2 2 0 012 2z"></path></svg><span class="min-w-0 flex-1 truncate text-left">' + esc(full) + '/</span></button><ul class="relative before:absolute before:inset-y-0 before:left-(--guide) before:w-px before:bg-border" style="--guide:' + (14.5 + depth * 14) + 'px">' + tree(inside, base + full + '/', depth + 1) + '</ul></li>';
    });
    list.forEach(function (f) { if (f.path.slice(base.length).indexOf('/') < 0) out += row(f, depth); });
    return out;
  }

  var PRESSED = 'aria-pressed:bg-foreground/15 aria-pressed:text-foreground aria-pressed:inset-ring-1 aria-pressed:inset-ring-foreground';
  var BUTTON = 'h-8 px-3 text-[12.5px] rounded-md border border-input bg-card hover:bg-accent inline-flex items-center gap-1.5';
  var DOWN = '<path d="M7 10l5 5 5-5"></path>';
  function option(id, label, icon, role, cls) {
    return '<button type="button" id="' + id + '" role="' + (role || 'menuitemcheckbox') + '" ' + (role === 'menuitem' ? '' : 'aria-checked="false" ') + 'class="group flex w-full items-center gap-2.5 px-2 py-1.5 rounded-xs text-left hover:bg-accent hover:text-accent-foreground focus:bg-accent focus:text-accent-foreground focus:outline-hidden ' + (cls || '') + '">' + svg(14, icon, 'shrink-0 text-muted-foreground') + '<span>' + label + '</span>' + svg(13, '<polyline points="20 6 9 17 4 12"></polyline>', 'ml-auto invisible group-aria-checked:visible', 2) + '</button>';
  }
  var LINE = '<div role="separator" class="my-1 h-px bg-border"></div>';
  function toolbar() {
    var add = 0, del = 0;
    data.files.forEach(function (f) { add += f.add; del += f.del; });
    return '<section class="relative flex flex-wrap items-center justify-between max-sm:justify-start gap-x-3 max-sm:gap-x-1.5 gap-y-2 min-w-0 lg:col-span-2 in-data-wide:mx-auto in-data-wide:w-full in-data-wide:max-w-[1352px]" aria-label="Diff view">' +
      '<p class="text-[13px] text-muted-foreground max-sm:w-full"><span class="font-medium text-foreground">' + data.files.length + ' files changed</span> <span class="ml-1 font-mono text-xs">' + counts(add, del, '') + '</span></p>' +
      '<div class="flex flex-wrap items-center gap-1.5"><button type="button" id="diff-files-phone-toggle" aria-expanded="false" aria-controls="diff-files-outline" class="sm:hidden text-muted-foreground aria-expanded:bg-accent aria-expanded:text-foreground ' + BUTTON + '">Files' + svg(12, DOWN, '', 1.5) + '</button>' +
      '<button type="button" data-symbol-find aria-haspopup="dialog" title="Find symbol (s)" class="' + BUTTON + ' max-sm:w-8 max-sm:justify-center max-sm:px-0">' + svg(13, '<path d="M8 4c-2 0-3 1-3 3v2c0 1.5-1 3-2 3 1 0 2 1.5 2 3v2c0 2 1 3 3 3M16 4c2 0 3 1 3 3v2c0 1.5 1 3 2 3-1 0-2 1.5-2 3v2c0 2-1 3-3 3"></path>', 'text-muted-foreground') + '<span class="max-sm:sr-only">Find symbol</span></button>' +
      '<div id="diff-view-menu" class="sm:relative max-sm:-order-1"><button type="button" aria-haspopup="menu" aria-expanded="false" class="' + BUTTON + '">' + svg(13, '<path d="M3 7h9M18 7h3M3 17h3M12 17h9"></path><circle cx="15" cy="7" r="2.5"></circle><circle cx="9" cy="17" r="2.5"></circle>', 'text-muted-foreground') + 'View' + svg(12, DOWN, '', 1.5) + '</button>' +
      '<div hidden role="menu" aria-label="View" class="absolute left-0 sm:left-auto sm:right-0 top-full z-50 mt-1.5 min-w-[13rem] rounded-md border border-border bg-popover text-popover-foreground shadow-md p-1 text-[13px]"><div role="group" aria-label="Diff layout" class="max-md:hidden">' +
      option('diff-view-unified', 'Unified', '<path d="M3 6h18M3 12h18M3 18h18"></path>', 'menuitemradio') + option('diff-view-split', 'Split', '<rect x="3" y="3" width="8" height="18" rx="1"></rect><rect x="13" y="3" width="8" height="18" rx="1"></rect>', 'menuitemradio') + LINE + '</div>' +
      option('diff-wide-toggle', 'Full width', '<path d="M7 8l-4 4 4 4M17 8l4 4-4 4M3 12h18"></path>', '', 'max-[1399.98px]:hidden') +
      option('diff-single-file', 'Single file', '<path d="M14 2H6a2 2 0 00-2 2v16a2 2 0 002 2h12a2 2 0 002-2V8z"></path><polyline points="14 2 14 8 20 8"></polyline>') +
      option('diff-wrap-toggle', 'Wrap lines', '<path d="M3 6h18M3 12h15a3 3 0 010 6h-4M3 18h7"></path><polyline points="16 16 14 18 16 20"></polyline>') +
      option('diff-ws-toggle', 'Hide whitespace', '<path d="M17.94 17.94A10.07 10.07 0 0112 20C5 20 1 12 1 12a18.45 18.45 0 015.06-5.94M9.9 4.24A9.12 9.12 0 0112 4c7 0 11 8 11 8a18.5 18.5 0 01-2.16 3.19m-6.72-1.07a3 3 0 11-4.24-4.24M1 1l22 22"></path>') + LINE +
      option('diff-collapse-all', 'Collapse all', '<polyline points="7 15 12 20 17 15"></polyline><polyline points="7 9 12 4 17 9"></polyline>', 'menuitem') + '</div></div></div></section>';
  }
  function panel() {
    function toggle(id, label, icon, cls) { return '<button type="button" id="' + id + '" aria-pressed="false" title="' + label + '" aria-label="' + label + '" class="h-6 w-6 inline-grid place-items-center hover:bg-accent text-muted-foreground ' + (cls || '') + ' ' + PRESSED + '">' + svg(13, icon) + '</button>'; }
    return '<aside id="diff-files-outline" aria-label="Changed files" class="max-sm:hidden border border-border rounded-md bg-card p-3 lg:sticky lg:top-[62px] lg:col-start-1 lg:row-start-2 self-start max-h-[80vh] overflow-auto">' +
      '<div class="flex items-center justify-between gap-2 px-1"><div class="flex min-w-0 items-center gap-1"><button type="button" id="diff-files-toggle" aria-expanded="false" aria-controls="diff-files-body" aria-label="Files" class="lg:hidden h-6 w-6 inline-grid place-items-center rounded-sm text-muted-foreground hover:text-foreground">' + svg(10, '<polyline points="6 9 12 15 18 9"></polyline>', '-rotate-90 transition-transform', 2.5) + '</button><h2 class="h-7 inline-flex items-center gap-1.5 text-[12.5px] font-medium">Files <span class="font-mono text-xs font-normal text-muted-foreground">' + data.files.length + '</span></h2></div>' +
      '<div class="inline-flex items-center border border-border bg-card rounded-sm overflow-hidden" role="group" aria-label="File list layout">' + toggle('diff-files-list-btn', 'List view', '<path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01"></path>') + toggle('diff-files-tree-btn', 'Tree view', '<path d="M21 12h-8M21 6H8M21 18h-8M3 6v4c0 1.1.9 2 2 2h3M3 10v6c0 1.1.9 2 2 2h3"></path>', 'border-l border-border') + '</div></div>' +
      '<div id="diff-files-body" class="max-lg:hidden mt-3"><div class="mb-3 px-1"><p id="diff-viewed-count" class="mb-1.5 text-xs text-muted-foreground"></p><div class="h-1 rounded-full bg-muted overflow-hidden" role="progressbar" aria-label="Files viewed"><div id="diff-viewed-bar" class="h-full bg-success" style="width:0"></div></div></div>' +
      (data.files.length > 10 ? '<input id="diff-files-search" type="search" autocomplete="off" aria-label="Find a file" placeholder="Find a file…" class="mb-2 h-8 w-full rounded-md border border-input bg-field px-2.5 text-[12.5px] placeholder:text-muted-foreground focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring"/>' : '') +
      '<ul id="diff-files-list" class="text-[12.5px] [&>li:not([hidden])~li]:border-t [&>li]:border-border">' + data.files.map(function (f) { return row(f, -1); }).join('') + '</ul><ul id="diff-files-tree" hidden class="text-[12.5px]">' + tree(data.files, '', 0) + '</ul></div></aside>';
  }

  if (bare) {
    mount.innerHTML = data.files.map(function (f) {
      return '<details id="diff-' + f.i + '" class="rounded-md border border-border overflow-hidden bg-card"' + (startsClosed(f) ? '' : ' open') + '><summary class="px-3 py-2 bg-muted/40 flex items-center gap-2 text-[12.5px] cursor-pointer"><span class="font-mono font-medium truncate min-w-0 [direction:rtl]"><bdi>' + esc(name(f)) + '</bdi></span>' + window.czDiffMark(f.mark) + '<span class="ml-auto font-mono text-xs shrink-0">' + counts(f.add, f.del) + '</span></summary><div class="diff-file-body border-t border-border">' + body(f) + '</div></details>';
    }).join('');
  } else {
    mount.innerHTML = '<div id="diff-root" data-view="split" class="in-data-wide:mx-[calc(50%-50vw+1.5rem)] grid grid-cols-[minmax(0,1fr)] lg:grid-cols-[280px_minmax(0,1fr)] lg:grid-rows-[auto_1fr] gap-4 max-sm:gap-3">' + toolbar() + panel() +
      '<div class="@container space-y-6 min-w-0 lg:col-start-2 lg:row-start-2">' + data.files.map(card).join('') +
      '<nav id="diff-file-nav" aria-label="Files" hidden class="flex items-center justify-between gap-2"><button type="button" data-step="-1" class="h-8 px-3 rounded-md border border-input bg-card text-[13px] hover:bg-accent disabled:pointer-events-none disabled:opacity-50">Previous file</button><span id="diff-file-position" class="text-[12.5px] text-muted-foreground"></span><button type="button" data-step="1" class="h-8 px-3 rounded-md border border-input bg-card text-[13px] hover:bg-accent disabled:pointer-events-none disabled:opacity-50">Next file</button></nav></div></div>';
  }

  mount.addEventListener('click', function (e) {
    var b = e.target.closest('[data-expand]');
    if (!b) return;
    var box = b.closest('.diff-file-body'), f = data.files[+box.parentElement.id.slice(5)], from = +b.dataset.from, to = +b.dataset.to, dir = b.dataset.expand;
    if (dir === 'up') from = Math.max(from, to - STEP + 1);
    if (dir === 'down') to = Math.min(to, from + STEP - 1);
    for (var at = from; at <= to; at++) f.lines[at].shown = true;
    if (dir !== 'down' && f.lines[to + 1]) f.lines[to + 1].starts = false;
    box.innerHTML = body(f);
    if (window.czDiffWrap) window.czDiffWrap();
  });
  function closeMenus(keep) { document.querySelectorAll('details[data-pop][open]').forEach(function (d) { if (d !== keep) d.open = false; }); }
  document.addEventListener('click', function (e) { closeMenus(e.target.closest('details[data-pop]')); });
  document.addEventListener('keydown', function (e) { if (e.key === 'Escape') closeMenus(); });
  if (bare) return;

  var root = el('diff-root'), sections = Array.from(root.querySelectorAll('.diff-file'));
  function links(s) { return root.querySelectorAll('#diff-files-body a[href="#' + s.id + '"]'); }
  function collapse(s, on) {
    s.querySelector('.diff-file-body').hidden = on;
    s.querySelector('.diff-file-caret').style.transform = on ? 'rotate(-90deg)' : '';
    s.querySelector('.diff-file-toggle').setAttribute('aria-expanded', !on);
    el('diff-collapse-all').querySelector('span').textContent = sections.every(function (x) { return x.querySelector('.diff-file-body').hidden; }) ? 'Expand all' : 'Collapse all';
  }
  function mark(s, view) {
    viewed[s.id] = view;
    s.querySelector('.diff-viewed-box').checked = view === 'viewed';
    s.querySelector('[data-changed]').hidden = view !== 'changed';
    s.querySelector('[data-name]').classList.toggle('text-muted-foreground', view === 'viewed');
    links(s).forEach(function (a) { a.dataset.view = view; });
    collapse(s, view === 'viewed' || view === 'changed' && startsClosed(data.files[sections.indexOf(s)]));
    var n = sections.filter(function (x) { return viewed[x.id] === 'viewed'; }).length;
    el('diff-viewed-count').textContent = n + ' of ' + sections.length + ' viewed';
    el('diff-viewed-bar').style.width = n * 100 / sections.length + '%';
  }
  function activate(i) {
    nav.active = i;
    sections.forEach(function (s, j) { s.toggleAttribute('data-active', j === i); links(s).forEach(function (a) { a.setAttribute('aria-current', j === i); }); });
    el('diff-file-position').textContent = 'File ' + (i + 1) + ' of ' + sections.length;
    root.querySelectorAll('[data-step]').forEach(function (b) { b.disabled = !sections[i + +b.dataset.step]; });
    if ('single' in root.dataset && viewed[sections[i].id] !== 'viewed') collapse(sections[i], false);
  }
  function check(id, on) { el(id).setAttribute('aria-checked', on); }
  function view(v) { root.dataset.view = v; check('diff-view-unified', v === 'unified'); check('diff-view-split', v === 'split'); }
  function single(on) { root.toggleAttribute('data-single', on); el('diff-file-nav').hidden = !on; check('diff-single-file', on); activate(nav.active); }
  function wrap(on) { root.classList.toggle('wrap-lines', on); if (window.czDiffWrap) window.czDiffWrap(); check('diff-wrap-toggle', on); }
  function wide(on) { document.documentElement.toggleAttribute('data-wide', on); check('diff-wide-toggle', on); }
  function layout(l) {
    el('diff-files-list').hidden = l !== 'list'; el('diff-files-tree').hidden = l !== 'tree';
    el('diff-files-list-btn').setAttribute('aria-pressed', l === 'list'); el('diff-files-tree-btn').setAttribute('aria-pressed', l === 'tree');
  }
  function openPanel(on) {
    el('diff-files-body').classList.toggle('max-lg:hidden', !on); el('diff-files-outline').classList.toggle('max-sm:hidden', !on);
    el('diff-files-toggle').setAttribute('aria-expanded', on); el('diff-files-phone-toggle').setAttribute('aria-expanded', on);
    el('diff-files-toggle').firstElementChild.classList.toggle('-rotate-90', !on);
  }
  var menu = el('diff-view-menu'), trigger = menu.firstElementChild, list = menu.lastElementChild;
  function openMenu(on) { list.hidden = !on; trigger.setAttribute('aria-expanded', on); }
  function isOn(id) { return el(id).getAttribute('aria-checked') === 'true'; }
  var toggles = {
    'diff-view-unified': function () { view('unified'); }, 'diff-view-split': function () { view('split'); },
    'diff-single-file': function () { single(!isOn('diff-single-file')); }, 'diff-wrap-toggle': function () { wrap(!isOn('diff-wrap-toggle')); },
    'diff-wide-toggle': function () { wide(!isOn('diff-wide-toggle')); },
    'diff-ws-toggle': function () { var on = !isOn('diff-ws-toggle'); root.classList.toggle('hide-ws', on); check('diff-ws-toggle', on); },
    'diff-collapse-all': function () { var on = sections.some(function (s) { return !s.querySelector('.diff-file-body').hidden; }); sections.forEach(function (s) { collapse(s, on); }); },
    'diff-files-list-btn': function () { layout('list'); }, 'diff-files-tree-btn': function () { layout('tree'); },
    'diff-files-toggle': function () { openPanel(el('diff-files-toggle').getAttribute('aria-expanded') !== 'true'); },
    'diff-files-phone-toggle': function () { openPanel(el('diff-files-phone-toggle').getAttribute('aria-expanded') !== 'true'); },
  };
  document.addEventListener('click', function (e) { if (!menu.contains(e.target)) openMenu(false); });
  document.addEventListener('keydown', function (e) { if (e.key === 'Escape' && !list.hidden) { openMenu(false); trigger.focus(); } });
  root.addEventListener('click', function (e) {
    if (trigger.contains(e.target)) return openMenu(list.hidden);
    var b = e.target.closest('button, a, .diff-file-header');
    if (!b) return;
    if (toggles[b.id]) return toggles[b.id]();
    if (b.dataset.step) { activate(nav.active + +b.dataset.step); return root.scrollIntoView(); }
    if (b.matches('.diff-tree-folder')) { var open = b.getAttribute('aria-expanded') !== 'true'; b.setAttribute('aria-expanded', open); b.nextElementSibling.hidden = !open; return; }
    if (b.matches('#diff-files-body a')) { var s = el(b.hash.slice(1)); activate(sections.indexOf(s)); collapse(s, false); if (matchMedia('(width < 64rem)').matches) openPanel(false); return; }
    if (b.matches('.diff-file-toggle, .diff-file-header') && !e.target.closest('label, a')) { var f = b.closest('.diff-file'); collapse(f, !f.querySelector('.diff-file-body').hidden); }
  });
  root.addEventListener('change', function (e) { if (e.target.matches('.diff-viewed-box')) mark(e.target.closest('.diff-file'), e.target.checked ? 'viewed' : ''); });
  root.addEventListener('input', function (e) {
    if (e.target.id !== 'diff-files-search') return;
    var q = e.target.value.toLowerCase();
    root.querySelectorAll('#diff-files-body li[data-path]').forEach(function (li) { li.hidden = li.dataset.path.toLowerCase().indexOf(q) < 0; });
    root.querySelectorAll('#diff-files-body li[data-folder]').forEach(function (li) { li.hidden = !li.querySelector('li[data-path]:not([hidden])'); });
  });

  view(state.view === 'unified' ? 'unified' : 'split');
  wrap(matchMedia('(width < 40rem)').matches);
  wide(state.wide === 'on');
  layout(nav.layout);
  sections.forEach(function (s, i) { mark(s, ''); if (startsClosed(data.files[i])) collapse(s, true); });
  if (state.viewed) { mark(sections[0], 'viewed'); if (state.viewed === 'changed') mark(sections[1], 'changed'); }
  if (state.ws === 'hide') toggles['diff-ws-toggle']();
  activate(0);
  single(state.single === 'on');
  if (state.menu === 'view') openMenu(true);
  if (state.panel) openPanel(true);
})();
