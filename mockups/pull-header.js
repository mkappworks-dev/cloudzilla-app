/* The Stack and Blocked buttons in a pull request's header, the same on all five tabs. `pr.html` calls czPullHeader with
   its state; the pages that hold one tab each read the last state it saved, so moving between tabs stays consistent. */
(function () {
  var KEY = 'cz-mock-pull-header';
  var PULL = '<path d="M1.5 3.25a2.25 2.25 0 113 2.122v5.256a2.251 2.251 0 11-1.5 0V5.372A2.25 2.25 0 011.5 3.25zm5.677-.177L9.573.677A.25.25 0 0110 .854V2.5h1A2.5 2.5 0 0113.5 5v5.628a2.251 2.251 0 11-1.5 0V5a1 1 0 00-1-1h-1v1.646a.25.25 0 01-.427.177L7.177 3.427a.25.25 0 010-.354zM3.75 2.5a.75.75 0 100 1.5.75.75 0 000-1.5zm0 9.5a.75.75 0 100 1.5.75.75 0 000-1.5zm8.25.75a.75.75 0 101.5 0 .75.75 0 00-1.5 0z"/>';
  var CHEVRON = '<svg class="text-muted-foreground" width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M7 10l5 5 5-5"></path></svg>';
  var CHIP = 'inline-flex h-[22px] items-center gap-1.5 whitespace-nowrap rounded-full border px-2 text-xs font-medium focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring ';
  var PLAIN = 'border-input bg-card text-foreground hover:bg-accent';
  var STOP = 'border-destructive/30 bg-destructive/10 text-destructive hover:bg-destructive/15';
  var MENU = 'hidden absolute left-0 top-full z-50 mt-1.5 max-h-80 w-72 max-w-[calc(100vw-3rem)] overflow-y-auto rounded-md border border-border bg-popover p-1 text-[13px] text-popover-foreground shadow-md';
  var ITEM = 'flex items-center gap-2 rounded-xs px-2 py-1.5 hover:bg-accent focus:bg-accent focus:outline-hidden';

  function icon(stop, tone) {
    return '<svg class="shrink-0 ' + tone + '" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" aria-hidden="true"><circle cx="12" cy="12" r="9"></circle><path d="' + (stop ? 'M15 9l-6 6M9 9l6 6' : 'M12 7v5l3 2') + '"></path></svg>';
  }
  function stack(d) {
    if (d.members.length < 2) return '';
    var at = d.members.findIndex(function (m) { return m.here; });
    var rows = d.members.slice().reverse().map(function (m) {
      var body = '<svg class="shrink-0 ' + (m.word === 'Draft' ? 'text-muted-foreground' : 'text-success') + '" width="13" height="13" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">' + PULL + '</svg><span class="min-w-0"><span class="block truncate' + (m.here ? ' font-medium' : '') + '">' + m.title + '</span><span class="block text-xs text-muted-foreground"><span class="font-mono">#' + m.n + '</span> · ' + m.word + (m.here ? ' · This pull request' : '') + '</span></span>';
      return m.here ? '<div class="flex items-center gap-2 rounded-xs bg-accent px-2 py-1.5" aria-current="page">' + body + '</div>'
        : '<a role="menuitem" href="' + m.href + '" data-pull="' + m.n + '" class="' + ITEM + '">' + body + '</a>';
    }).join('');
    return '<div data-pull-chip data-dropdown class="group/stack flex sm:relative"><button type="button" aria-haspopup="menu" aria-expanded="false" class="' + CHIP + PLAIN + ' group-has-aria-busy/stack:opacity-60"><svg class="shrink-0 text-muted-foreground" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" aria-hidden="true"><path d="M12 2l10 5-10 5L2 7z"></path><path d="M2 12l10 5 10-5"></path><path d="M2 17l10 5 10-5"></path></svg>Stack ' + (at + 1) + ' of ' + d.members.length + CHEVRON + '</button>' +
      '<div role="menu" aria-label="Pull requests in this stack" class="' + MENU + '">' + rows + '<div class="flex items-center gap-2 px-2 py-1.5 font-mono text-xs text-muted-foreground"><span class="grid w-[13px] place-items-center" aria-hidden="true"><span class="h-1.5 w-1.5 rounded-full bg-muted-foreground"></span></span>main</div></div></div>';
  }
  function blocked(d) {
    if (!d.blockers.length) return '';
    var list = d.blockers.filter(function (b) { return b.stop; }).concat(d.blockers.filter(function (b) { return !b.stop; }));
    var stop = list[0].stop;
    var more = list.length - 1;
    var tone = CHIP + (stop ? STOP : PLAIN);
    if (!more) {
      return '<a data-pull-chip data-av="available" href="' + list[0].href + '" class="' + tone + '">' + icon(stop, stop ? '' : 'text-muted-foreground') + 'Blocked: ' + list[0].text + '</a>';
    }
    return '<div data-pull-chip data-av="available" data-dropdown class="flex min-w-0 sm:relative"><button type="button" aria-haspopup="menu" aria-expanded="false" aria-label="Blocked: ' + list[0].text + ' and ' + more + ' more" class="' + tone + ' min-w-0">' + icon(stop, stop ? '' : 'text-muted-foreground') + '<span class="truncate">Blocked: ' + list[0].text + '</span><span class="font-mono">+' + more + '</span>' + CHEVRON + '</button>' +
      '<div role="menu" aria-label="What blocks this merge" class="' + MENU + '">' + list.map(function (b) {
        return '<a role="menuitem" href="' + b.href + '" class="' + ITEM + '">' + icon(b.stop, b.stop ? 'text-destructive' : 'text-muted-foreground') + b.text + '</a>';
      }).join('') + '</div></div>';
  }
  function draw(d) {
    var row = document.querySelector('[data-pull-header]');
    row.querySelectorAll('[data-pull-chip]').forEach(function (el) { el.remove(); });
    row.insertAdjacentHTML('afterbegin', stack(d));
    row.insertAdjacentHTML('beforeend', blocked(d));
    // A lone status would sit on a line of its own, so it joins the line above.
    var alone = d.members.length < 2 && !d.blockers.length;
    var ci = Array.from(row.parentElement.querySelectorAll('a[href^="actions_run"]'));
    if (alone) {
      row.previousElementSibling.append.apply(row.previousElementSibling, ci);
    } else {
      row.prepend.apply(row, ci);
      if (d.members.length > 1) row.prepend(row.querySelector('.group\\/stack'));
    }
    row.hidden = alone;
  }

  window.czPullHeader = function (d, save) {
    draw(d);
    if (save) sessionStorage.setItem(KEY, JSON.stringify(save));
  };
  var mount = document.querySelector('[data-pull-header]');
  if (!mount || mount.dataset.pullHeader === 'live') return;
  var saved = mount.dataset.pullHeader !== 'fixed' && JSON.parse(sessionStorage.getItem(KEY));
  draw(saved || {
    members: mount.dataset.pullHeader === 'fixed'
      ? [{ n: 340, title: 'Scopes table and model', word: 'Open', href: 'pr.html#pull=340' }, { n: 349, title: 'fix: retry webhook deliveries with backoff', word: 'Open', here: true }, { n: 350, title: 'Scope badges in token list', word: 'Draft', href: '#' }]
      : [{ n: 340, title: 'Scopes table and model', word: 'Open', href: 'pr.html#pull=340' }, { n: 341, title: 'Add OAuth scopes to access tokens', word: 'Open', here: true }, { n: 342, title: 'Scope badges in token list', word: 'Draft', href: 'pr.html#pull=342' }],
    blockers: [{ text: 'Conflicts with main', stop: true, href: 'pr.html#merge=conflicts' }, { text: 'ada-silva requested changes', stop: true, href: 'pr.html#merge=changes' }, { text: '1 of 2 approvals', href: 'pr.html#merge=needs' }],
  });
})();
