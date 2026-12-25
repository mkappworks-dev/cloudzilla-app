(function () {
  var $ = function (id) { return document.getElementById(id); };
  var q = new URLSearchParams(location.search);
  var form = $('import-form'), urlInput = $('import-url'), nameInput = $('import-name'), mirror = $('import-mirror');
  var more = Array.prototype.slice.call(document.querySelectorAll('[data-more]'));
  var mirrorNote = $('mirror-note').textContent, open = false, nameEdited = false;

  function host() { try { return new URL(urlInput.value.trim()).hostname; } catch (_) { return ''; } }

  function tokenSteps(provider, origin) {
    var a = function (path, text) {
      return '<a href="' + origin + path + '" target="_blank" rel="noopener noreferrer" class="font-medium text-foreground underline underline-offset-2">' + text + '<span class="sr-only"> (opens in a new tab)</span></a>';
    };
    var code = function (text) { return '<span class="font-mono">' + text + '</span>'; };
    var gitlab = provider === 'gitlab';
    var steps = gitlab ? [
      'Open ' + a('/-/user_settings/personal_access_tokens?scopes=read_api,read_repository', 'a new personal access token') + ' and give it a name.',
      'Tick ' + code('read_api') + ' and ' + code('read_repository') + " if they aren't already.",
      'Generate the token, copy it and paste it above. GitLab shows it only once.'
    ] : [
      'Open ' + a('/settings/personal-access-tokens/new?contents=read&amp;issues=read&amp;pull_requests=read', 'a new fine-grained token') + ' and give it a name.',
      "Pick the repository's owner as the resource owner. Under Repository access, select this repository.",
      "Set Contents, Issues and Pull requests to read-only if they aren't already.",
      'Generate the token, copy it and paste it above. GitHub shows it only once.'
    ];
    return '<div class="rounded-md border border-border bg-muted/40 p-3 text-[12.5px] text-muted-foreground"><p class="font-medium text-foreground">How to get a token</p>' +
      '<ol class="mt-1.5 list-decimal pl-5 flex flex-col gap-1">' + steps.map(function (s) { return '<li>' + s + '</li>'; }).join('') + '</ol>' +
      (gitlab ? '' : '<p class="mt-2">For a public repository, ' + a('/settings/tokens/new', 'a classic token') + " with no scopes is enough. If you can't pick a private repository in step 2, use a classic token with the " + code('repo') + ' scope.</p>') + '</div>';
  }

  function sync() {
    var wants = more.some(function (c) { return c.checked; });
    var known = { 'github.com': 'github', 'www.github.com': 'github', 'gitlab.com': 'gitlab' }[host()] || '';
    var source = known || (host() && form.provider.value) || '';
    more.forEach(function (c) {
      c.disabled = mirror.checked;
      c.parentNode.classList.toggle('bg-muted', mirror.checked);
      c.nextElementSibling.classList.toggle('opacity-50', mirror.checked);
      c.parentNode.classList.toggle('cursor-pointer', !mirror.checked);
      c.parentNode.classList.toggle('hover:bg-accent', !mirror.checked);
      c.parentNode.classList.toggle('cursor-not-allowed', mirror.checked);
    });
    mirror.disabled = wants;
    $('more-note').textContent = mirror.checked ? 'Untick "Keep this repository in sync" below to bring these. A repository in sync is read-only.'
      : "These need an access token. People keep their name from the source, marked as imported. They can't be combined with keeping the repository in sync.";
    $('mirror-note').textContent = wants ? "Untick the options above to use this. A repository in sync is read-only, so it can't hold what they bring." : mirrorNote;
    $('mirror-box').classList.toggle('bg-muted', wants);
    $('mirror-box').classList.toggle('bg-card', !wants && !mirror.checked);
    mirror.parentNode.classList.toggle('cursor-pointer', !wants);
    mirror.parentNode.classList.toggle('cursor-not-allowed', wants);
    $('mirror-title').classList.toggle('opacity-50', wants);
    $('mirror-box').classList.toggle('border-ring/60', mirror.checked);
    $('mirror-box').classList.toggle('bg-ring/5', mirror.checked);
    $('mirror-box').classList.toggle('border-border', !mirror.checked);
    $('mirror-interval-row').hidden = !mirror.checked;
    $('provider-box').hidden = !(wants && host() && !known);
    $('cred-toggle').hidden = wants;
    $('cred-toggle').setAttribute('aria-expanded', open ? 'true' : 'false');
    $('cred-chevron').classList.toggle('rotate-90', open);
    $('import-credentials').hidden = !(open || wants);
    $('username-box').hidden = wants;
    $('token-box').classList.toggle('sm:col-span-2', wants);
    $('token-star').hidden = !wants;
    $('import-token').required = wants;
    $('token-steps').hidden = !wants;
    $('token-steps').innerHTML = source ? tokenSteps(source, known ? 'https://' + known + '.com' : new URL(urlInput.value.trim()).origin)
      : '<p class="text-[12px] text-muted-foreground">' + (host() ? 'Choose what the source runs on to see how to get a token.' : "Enter the source's URL to see how to get a token.") + '</p>';
    $('help-plain').hidden = wants;
    $('cred-once').hidden = mirror.checked;
    $('cred-stored').hidden = !mirror.checked;
    $('public-box').hidden = !(wants && form.visibility.value === 'public');
  }

  $('cred-toggle').addEventListener('click', function () { open = !open; sync(); });
  form.addEventListener('change', sync);
  nameInput.addEventListener('input', function () { nameEdited = true; });
  urlInput.addEventListener('input', function () {
    sync();
    if (nameEdited) return;
    var path = urlInput.value.trim().replace(/[?#].*$/, '').replace(/\/+$/, '');
    nameInput.value = path.slice(path.lastIndexOf('/') + 1).replace(/\.git$/, '').replace(/[^A-Za-z0-9._-]/g, '-');
  });

  var BTN = 'inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-md font-medium transition-colors ';
  var OUTLINE = BTN + 'border border-input bg-card hover:bg-accent hover:text-accent-foreground h-8 px-3 text-xs';
  var CARD = 'border border-border rounded-lg bg-card p-6';
  var ALL = [['Labels', 12], ['Milestones', 4], ['Issues', 1284], ['Pull requests', 903], ['Comments', 8120], ['Reviews', 1410], ['Review conversations', 2208], ['Releases', 36], ['Release files', 140], ['Wiki pages', 58]];

  function kinds(at, stopped, missing) {
    return '<div class="mt-4 overflow-x-auto"><table class="w-full text-[13px]"><caption class="sr-only">What has arrived</caption><thead>' +
      '<tr class="border-b border-border text-left text-[12px] text-muted-foreground"><th scope="col" class="py-2 pr-4 font-medium">Kind</th>' +
      '<th scope="col" class="py-2 pr-4 text-right font-medium">Imported</th><th scope="col" class="py-2 pr-4 text-right font-medium">Missing</th>' +
      '<th scope="col" class="hidden py-2 pr-4 text-right font-medium sm:table-cell">Left out</th><th scope="col" class="py-2 font-medium">State</th></tr></thead><tbody>' +
      ALL.map(function (k, i) {
        var done = at === null || i < at, now = i === at;
        var n = done ? k[1] : now ? Math.round(k[1] / 3) : 0;
        var miss = missing && missing[k[0]] || 0, left = done && k[0] === 'Comments' ? 17 : 0;
        var state = done ? 'Done' : stopped ? 'Stopped' : now ? 'In progress' : 'Waiting';
        return '<tr class="border-b border-border last:border-0"><th scope="row" class="py-2 pr-4 text-left font-normal">' + k[0] + '</th>' +
          '<td class="py-2 pr-4 text-right tabular-nums">' + (n - (done ? miss : 0)).toLocaleString('en-US') + '</td>' +
          '<td class="py-2 pr-4 text-right tabular-nums ' + (miss ? 'text-destructive font-medium' : 'text-muted-foreground') + '">' + miss + '</td>' +
          '<td class="hidden py-2 pr-4 text-right tabular-nums text-muted-foreground sm:table-cell">' + left + '</td>' +
          '<td class="py-2 whitespace-nowrap ' + (state === 'In progress' ? 'font-medium' : 'text-muted-foreground') + '">' + state + '</td></tr>';
      }).join('') + '</tbody></table></div>';
  }

  function busy(text, note) {
    var icon = note === undefined
      ? '<svg class="animate-spin text-muted-foreground" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><path d="M21 12a9 9 0 11-6.219-8.56"></path></svg>'
      : '<svg class="text-muted-foreground" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><circle cx="12" cy="12" r="9"></circle><path d="M12 7v5l3 2"></path></svg>';
    return '<div><p class="text-[13.5px] font-medium inline-flex items-center gap-2">' + icon + '<span>' + text + '</span></p>' +
      (note ? '<p class="mt-1 text-[12.5px] text-muted-foreground">' + note + '</p>' : '') + '</div>';
  }
  function says(title, note, warn) {
    return '<p class="text-[13.5px] font-medium' + (warn ? ' text-warning' : '') + '">' + title + '</p>' + (note || '');
  }
  var progress = function (text) { return '<p class="mt-2 text-[12.5px] text-muted-foreground font-mono break-all">' + text + '</p>'; };
  var link = '<a href="repo.html" class="mt-2 inline-block text-[13px] text-primary hover:underline">Open malith/cloudzilla →</a>';
  var leave = function (all) {
    return '<p class="mt-4 text-[12.5px] text-muted-foreground">You can leave this page: the import keeps running. ' +
      (all ? 'Large projects can take hours, because the source limits how fast it can be read.' : 'Large repositories can take several minutes.') + '</p>';
  };
  var ends = '<p class="mt-1 text-[12.5px] text-muted-foreground">It ends by itself after 7 days. What has arrived stays.</p>';
  var why = function (text) { return '<p class="mt-1 text-[13px]">' + text + '</p>'; };

  function retry(title, ask) {
    return '<section aria-labelledby="import-retry-title" class="' + CARD + '"><h2 id="import-retry-title" class="text-[15px] font-semibold">' + title + '</h2>' +
      '<p class="mt-1 text-[13px] text-muted-foreground">Reads the source again and brings only what isn\'t here yet. What was changed or deleted here stays that way.</p>' +
      '<form action="repo_import.html" class="mt-4 flex flex-col gap-4 max-w-xl"><input type="hidden" name="id" value="1"/><input type="hidden" name="state" value="running"/>' +
      '<div><label for="import-retry-token" class="block text-[12px] font-medium text-muted-foreground mb-1.5">Access token<span class="text-destructive ml-0.5" aria-hidden="true">*</span></label>' +
      '<input id="import-retry-token" type="password" required autocomplete="new-password" class="w-full bg-field border border-input rounded-md px-2.5 py-2 text-[13px] text-foreground focus:outline-hidden focus:border-ring"/>' +
      '<p class="mt-1 text-[12px] text-muted-foreground">The token of the import was deleted when it stopped. This one is kept only until the import ends.</p></div>' + tokenSteps('github', 'https://github.com') +
      (ask ? '<label class="border border-warning/40 bg-warning/10 rounded-md p-3 flex items-start gap-3 cursor-pointer"><input type="checkbox" required class="mt-0.5 h-4 w-4 accent-ring"/><span><span class="block text-[13.5px] font-medium">The source is private: publish it here anyway</span><span class="mt-0.5 block text-[12.5px] text-muted-foreground">Everyone who can open this site will be able to read malith/cloudzilla.</span></span></label>' : '') +
      '<div><button type="submit" class="' + BTN + 'bg-primary text-primary-foreground hover:bg-primary/90 h-9 px-4 text-sm">' + title + '</button></div></form></section>';
  }
  function list(id, title, note, items) {
    return '<section aria-labelledby="' + id + '" class="' + CARD + '"><h2 id="' + id + '" class="text-[15px] font-semibold">' + title + '</h2>' +
      (note ? '<p class="mt-1 text-[13px] text-muted-foreground">' + note + '</p>' : '') + '<ul class="mt-3 divide-y divide-border text-[13px]">' +
      items.map(function (it) {
        return '<li class="py-2 flex flex-col gap-0.5 sm:flex-row sm:gap-4"><span class="sm:w-48 shrink-0 font-medium wrap-anywhere">' +
          (it[2] ? '<a href="#" class="underline underline-offset-2">' + it[0] + '</a>' : it[0]) + '</span><span class="min-w-0 text-muted-foreground wrap-anywhere">' + it[1] + '</span></li>';
      }).join('') + '</ul></section>';
  }
  var leftOut = list('import-left-title', 'Left out on purpose', "These have no place here, so a retry doesn't bring them.", [['17 comments', 'Internal notes are for members of the source project.'], ['1 wiki page', "Only Markdown pages are shown here. The file is in the wiki's history."]]);
  var missing = { 'Issues': 1, 'Release files': 1 };

  var STATES = {
    queued: [busy('Waiting for other imports to finish…', '') + leave(true), '', true],
    copying: [busy('Copying the code…') + progress('Receiving objects: 63% (2635/4182)') + leave(true), '', true],
    running: [busy('Importing comments…') + link + kinds(4) + leave(true), '', true],
    waiting: [busy('Waiting for GitHub until <time>14:32 UTC</time>', 'It limits how much can be read in an hour. The import goes on by itself.') + link + kinds(4) + leave(true), '', true],
    paused: [says('The import is paused', why('GitHub refused the token.') + ends, true) + link + kinds(4, true), retry('Continue the import'), true],
    private: [says('The import is paused', why('The source is private and the repository here is set to public. Confirm that to continue.') + ends, true), retry('Continue the import', true), true],
    cancelled: [says('The import was cancelled.', '<p class="mt-1 text-[13px] text-muted-foreground">What had arrived was kept.</p>') + link + kinds(6, true), retry('Continue the import')],
    done: [says('Import complete.') + link + kinds(null), leftOut],
    report: [says("Import complete, but 2 things didn't arrive.") + link + kinds(null, false, missing), retry('Fetch what is missing') +
      list('import-missing-title', "What didn't arrive", '', [['Issue #214', "It couldn't be saved here.", true], ['Release file', "cloudzilla-linux-arm64.tar.gz: It couldn't be fetched.", true]]) + leftOut],
    warning: [says('Import complete.', '<p class="mt-1 text-[13px] text-destructive">Git LFS: 1 of 12 objects couldn\'t be fetched from the source.</p>') + link, ''],
  };
  var failed = '<div id="import-status" class="border border-destructive/40 bg-destructive/10 rounded-lg p-6" role="alert"><p class="text-[13.5px] font-medium text-destructive">The import failed</p>' +
    '<p class="mt-1 text-[13px] text-foreground">GitHub has no such repository, or the token can\'t read it.</p><div class="mt-4"><a href="repo_import.html?more=1" class="' + OUTLINE + '">Try again</a></div></div>';

  function head(cancel) {
    return '<section class="mb-6 flex flex-wrap items-start justify-between gap-4"><div class="min-w-0"><h1 class="text-2xl font-semibold tracking-tight">Importing <span class="font-mono wrap-anywhere">malith/cloudzilla</span></h1>' +
      '<p class="mt-1 text-[13px] text-muted-foreground font-mono break-all">https://github.com/mkappworks/cloudzilla.git</p></div>' +
      (cancel ? '<a href="repo_import.html?id=1&state=cancelled" class="' + OUTLINE + '">Cancel import</a>' : '') + '</section>';
  }
  function show(name) {
    $('state-form').hidden = true;
    $('state-status').hidden = false;
    var st = STATES[name];
    $('state-status').innerHTML = head(st && st[2]) + '<div class="space-y-6">' +
      (st ? '<div id="import-status" class="' + CARD + '"><div role="status">' + st[0] + '</div></div>' + st[1] : failed) + '</div>';
  }

  function play() {
    var steps = [busy('Waiting for other imports to finish…', ''), busy('Importing…') + progress('Enumerating objects: 4182, done.'),
      busy('Importing…') + progress('Receiving objects: 63% (2635/4182)'), busy('Importing…') + progress('Resolving deltas: 100% (1904/1904), done.')];
    $('state-form').hidden = true;
    $('state-status').hidden = false;
    var i = 0;
    (function next() {
      if (i === steps.length) { location.href = 'repo.html'; return; }
      $('state-status').innerHTML = head(true) + '<div id="import-status" class="' + CARD + '" role="status">' + steps[i++] + leave(false) + '</div>';
      setTimeout(next, 1200);
    })();
  }

  form.addEventListener('submit', function (e) {
    e.preventDefault();
    location.href = 'repo_import.html?id=1' + (more.some(function (c) { return c.checked; }) ? '&state=running' : '');
  });

  if (q.get('url')) urlInput.value = q.get('url');
  if (q.get('name')) { nameInput.value = q.get('name'); nameEdited = true; }
  if (q.get('more')) {
    urlInput.value = 'https://git.example.com/a/b';
    more.forEach(function (c) { c.checked = true; });
    form.querySelector('[value=public]').checked = true;
  }
  if (q.get('source')) urlInput.value = { github: 'https://github.com/mkappworks/cloudzilla.git', gitlab: 'https://gitlab.com/mkappworks/cloudzilla.git' }[q.get('source')] || urlInput.value;
  if (q.get('sync')) mirror.checked = true;
  sync();
  if (q.get('id')) { if (q.get('state')) show(q.get('state')); else play(); }
})();
