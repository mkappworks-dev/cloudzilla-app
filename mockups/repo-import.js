(function () {
  var $ = function (id) { return document.getElementById(id); };
  var q = new URLSearchParams(location.search);
  var form = $('import-form'), urlInput = $('import-url'), nameInput = $('import-name'), mirror = $('import-mirror');
  var more = Array.prototype.slice.call(document.querySelectorAll('[data-more]'));
  var mirrorNote = $('mirror-note').textContent, open = false, nameEdited = false;

  function host() { try { return new URL(urlInput.value.trim()).hostname; } catch (_) { return ''; } }

  function tokenSteps(provider, packages) {
    var a = function (path, text) {
      return '<a href="https://' + provider + '.com' + path + '" target="_blank" rel="noopener noreferrer" class="font-medium text-foreground underline underline-offset-2">' + text + '<span class="sr-only"> (opens in a new tab)</span></a>';
    };
    var code = function (text) { return '<span class="font-mono">' + text + '</span>'; };
    var gitlab = provider === 'gitlab';
    var steps = gitlab ? [
      'Open ' + a('/-/user_settings/personal_access_tokens?scopes=read_api,read_repository' + (packages ? ',read_registry' : ''), 'a new personal access token') + ' and give it a name.',
      'Tick ' + code('read_api') + (packages ? ', ' + code('read_repository') + ' and ' + code('read_registry') : ' and ' + code('read_repository')) + " if they aren't already.",
      'Generate the token, copy it and paste it above. GitLab shows it only once.'
    ] : packages ? [
      'Open ' + a('/settings/tokens/new?scopes=repo,read:packages', 'a new classic token') + " and give it a name. GitHub's packages can't be read with a fine-grained one.",
      'Tick ' + code('repo') + ' and ' + code('read:packages') + " if they aren't already. For a public repository, " + code('read:packages') + ' alone is enough, or with ' + code('public_repo') + ' for discussions.',
      'Generate the token, copy it and paste it above. GitHub shows it only once.',
      'If an organization with single sign-on owns the repository, authorize the token for it.'
    ] : [
      'Open ' + a('/settings/personal-access-tokens/new?contents=read&amp;discussions=read&amp;issues=read&amp;pull_requests=read', 'a new fine-grained token') + ' and give it a name.',
      "Pick the repository's owner as the resource owner. Under Repository access, select this repository.",
      "Set Contents, Discussions, Issues and Pull requests to read-only if they aren't already.",
      'Generate the token, copy it and paste it above. GitHub shows it only once.'
    ];
    return '<div class="rounded-md border border-border bg-muted/40 p-3 text-[12.5px] text-muted-foreground"><p class="font-medium text-foreground">' + (packages ? 'How to get a token that can read packages' : 'How to get a token') + '</p>' +
      '<ol class="mt-1.5 list-decimal pl-5 flex flex-col gap-1">' + steps.map(function (s) { return '<li>' + s + '</li>'; }).join('') + '</ol>' +
      (gitlab ? '' : packages ? '<p class="mt-2">The ' + code('repo') + ' scope reaches every repository you have, so delete the token after the import. Only packages that are linked to the repository on GitHub arrive.</p>' : '<p class="mt-2">For a public repository, ' + a('/settings/tokens/new', 'a classic token') + " with no scopes is enough, or with the " + code('public_repo') + " scope for discussions. If you can't pick a private repository in step 2, use a classic token with the " + code('repo') + ' scope.</p>') + '</div>';
  }

  function sync() {
    var known = { 'github.com': 'github', 'www.github.com': 'github', 'gitlab.com': 'gitlab' }[host()] || '';
    var source = known || (host() && form.provider.value) || '';
    var off = function (c) { return c.name === 'discussions' && source === 'gitlab' || c.name === 'packages' && source === 'github' && known !== 'github'; };
    var wants = more.some(function (c) { return c.checked && !off(c); });
    var packages = form.packages.checked && !off(form.packages);
    more.forEach(function (c) {
      c.disabled = mirror.checked || off(c);
      c.parentNode.hidden = off(c);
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
    $('token-steps').innerHTML = source ? tokenSteps(source, packages)
      : '<p class="text-[12px] text-muted-foreground">' + (host() ? 'Choose what the source runs on to see how to get a token.' : "Enter the source's URL to see how to get a token.") + '</p>';
    // A hostname can hold quotes, so the typed origin goes in through the DOM and never into the HTML.
    if (source && !known && /^https?:\/\//i.test(urlInput.value.trim())) $('token-steps').querySelectorAll('a').forEach(function (a) { a.href = new URL(urlInput.value.trim()).origin + a.pathname + a.search; });
    $('help-plain').hidden = wants;
    $('cred-once').hidden = mirror.checked;
    $('cred-stored').hidden = !mirror.checked;
    $('public-box').hidden = !(wants && form.visibility.value === 'public');
    $('public-packages').hidden = !packages;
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
  var SOLID = BTN + 'bg-primary text-primary-foreground hover:bg-primary/90 h-8 px-3 text-xs';
  var CARD = 'border border-border rounded-lg bg-card p-6';
  var MUTED = 'text-muted-foreground';
  var KINDS = [['Labels', 12, true], ['Milestones', 4, true], ['Issues', 1284, true], ['Pull requests', 903, true], ['Comments', 8120], ['Reviews', 1410], ['Review conversations', 2208], ['Discussions', 96, true], ['Discussion replies', 412], ['Releases', 36, true], ['Release files', 140], ['Wiki pages', 58], ['Image tags', 74]];
  var STEP = {
    done: '<svg class="shrink-0 text-success" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.25" aria-hidden="true" focusable="false"><path d="M5 12.5l4.5 4.5L19 7.5"></path></svg>',
    active: '<svg class="shrink-0 motion-safe:animate-spin" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><path d="M21 12a9 9 0 11-6.219-8.56"></path></svg>',
    stopped: '<svg class="shrink-0 text-muted-foreground" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><path d="M7 12h10"></path></svg>',
    waiting: '<svg class="shrink-0 text-muted-foreground/60" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><circle cx="12" cy="12" r="7"></circle></svg>'
  };
  var SAID = { done: 'done', active: 'in progress', stopped: 'stopped', waiting: 'waiting' };

  function line(text, cls) { return '<p class="mt-0.5 ' + (cls || 'text-[13px] ' + MUTED) + '">' + text + '</p>'; }

  function steps(st) {
    var rows = (st.codeOnly ? [] : KINDS).map(function (k) { return { label: k[0], total: k[1], known: k[2] }; });
    rows.unshift({ label: 'Code', code: true });
    rows.forEach(function (r, i) {
      r.state = i < st.at ? 'done' : st.stopped ? 'stopped' : i === st.at && !st.queued ? 'active' : 'waiting';
      r.missing = r.state === 'done' && st.missing && st.missing[r.label] || 0;
      r.left = r.state === 'done' && r.label === 'Comments' ? 17 : 0;
      r.of = r.known && r.state !== 'done' ? r.total : 0;
      r.done = r.code ? 0 : r.state === 'done' ? r.total - r.missing : i === st.at && !st.queued ? Math.round(r.total / 3) : 0;
    });
    return rows;
  }

  function bar(rows, stoppedAt) {
    var color = function (r, i) {
      return { done: 'bg-success', active: 'bg-foreground/60 motion-safe:animate-pulse', waiting: 'bg-muted', stopped: i === stoppedAt ? 'bg-warning' : 'bg-muted' }[r.state];
    };
    var done = rows.filter(function (r) { return r.state === 'done'; }).length;
    var here = rows.reduce(function (n, r) { return n + r.done; }, 0);
    return '<div><div class="flex gap-1" aria-hidden="true">' + rows.map(function (r, i) { return '<span class="h-1.5 flex-1 rounded-full ' + color(r, i) + '"></span>'; }).join('') + '</div>' +
      '<p class="mt-2 flex flex-wrap justify-between gap-x-4 gap-y-1 text-[12px] text-muted-foreground tabular-nums"><span>' + done + ' of ' + rows.length + (rows.length === 1 ? ' step' : ' steps') + ' done</span>' +
      (here ? '<span>' + here.toLocaleString('en-US') + ' records here</span>' : '') + '</p></div>';
  }

  function step(r, progress) {
    var quiet = r.state === 'waiting' || r.state === 'stopped';
    return '<li class="flex min-w-0 items-center gap-3 bg-card px-5 py-3 text-[13px] sm:first:col-span-2 sm:last:even:col-span-2 sm:px-6">' + STEP[r.state] +
      '<div class="min-w-0 flex-1"><span class="' + (r.state === 'active' ? 'font-medium' : quiet ? MUTED : '') + '">' + r.label + '</span><span class="sr-only">, ' + SAID[r.state] + '</span>' +
      (r.code && r.state === 'active' && progress ? '<span class="block truncate font-mono text-[12px] text-muted-foreground">' + progress + '</span>' : '') +
      (r.missing || r.left ? '<span class="block text-[12px] text-muted-foreground">' + (r.missing ? '<span class="font-medium text-destructive">' + r.missing + ' missing</span>' : '') +
        (r.missing && r.left ? ' <span aria-hidden="true">·</span> ' : '') + (r.left ? r.left + ' left out' : '') + '</span>' : '') +
      (r.of && r.state === 'active' ? '<span class="mt-1.5 block h-1 overflow-hidden rounded-full bg-muted" aria-hidden="true"><span class="block h-full rounded-full bg-foreground/60" style="width:' + Math.floor(100 * r.done / r.of) + '%"></span></span>' : '') + '</div>' +
      (!r.code && (r.done || r.of || r.state === 'done') ? '<span class="shrink-0 tabular-nums' + (r.done ? '' : ' ' + MUTED) + '">' + r.done.toLocaleString('en-US') +
        (r.of ? ' <span class="text-muted-foreground">of ' + r.of.toLocaleString('en-US') + '</span>' : '') + '<span class="sr-only"> imported</span></span>' : '') + '</li>';
  }

  function panel(st) {
    var rows = steps(st), failed = st.mood === 'failed';
    return '<div id="import-status" class="rounded-lg border border-border bg-card overflow-hidden"><div class="flex flex-col gap-5 p-5 sm:p-6"><div class="flex flex-wrap items-start gap-x-4 gap-y-3">' +
      window.czImportIcon(st.mood, 'h-10 w-10', 20) +
      '<div class="min-w-0 flex-1 basis-56" role="' + (failed ? 'alert' : 'status') + '"><p class="text-[17px] font-semibold leading-snug tracking-tight">' + st.title + '</p>' + (st.note || '') + '</div>' +
      (st.repo ? '<a href="repo.html" class="' + (st.at > KINDS.length || st.codeOnly ? SOLID : OUTLINE) + '">Open repository</a>' : '') +
      (failed ? '<a href="repo_import.html?more=1" class="' + SOLID + '">Try again</a>' : '') + '</div>' +
      (failed ? '' : bar(rows, st.stopped ? st.at : -1)) + '</div>' +
      (failed || st.codeOnly ? '' : '<ul class="grid gap-px border-t border-border bg-border sm:grid-cols-2" aria-label="Steps">' + rows.map(function (r) { return step(r, st.progress); }).join('') + '</ul>') +
      (st.running ? '<div class="border-t border-border bg-muted/40 px-5 py-3 text-[12.5px] text-muted-foreground sm:px-6"><p>You can leave this page: the import keeps running, and <a href="my_repositories.html?imports=running" class="font-medium text-foreground underline underline-offset-2">Your repositories</a> links back here. ' +
        (st.codeOnly ? 'Large repositories can take several minutes.' : 'Large projects can take hours, because the source limits how fast it can be read.') + '</p></div>' : '') + '</div>';
  }

  function facts(st) {
    var fact = function (name, html) { return '<div><dt class="text-[12px] text-muted-foreground">' + name + '</dt><dd class="mt-0.5">' + html + '</dd></div>'; };
    return '<aside aria-labelledby="import-facts-title" class="rounded-md border border-border bg-card"><h2 id="import-facts-title" class="border-b border-border px-3 py-2 text-[12px] font-medium text-foreground">This import</h2>' +
      '<dl class="flex flex-col gap-3 p-3 text-[13px]">' +
      fact('From', '<a href="#" class="break-all hover:underline">https://github.com/mkappworks/cloudzilla</a>') +
      fact('To', '<span class="wrap-anywhere">malith/cloudzilla</span> <span class="text-muted-foreground">(' + (st.isPublic ? 'public' : 'private') + ')</span>') +
      fact('Brings', st.codeOnly ? 'Code only' : 'Code, issues, pull requests, wiki pages, releases, discussions and packages') +
      fact('Started', '<time>Dec 25, 2026 14:03 UTC</time>') + fact('Duration', '<span class="tabular-nums">20m 14s' + (st.running ? ' so far' : '') + '</span>') + '</dl></aside>';
  }

  function retry(title, ask) {
    return '<section aria-labelledby="import-retry-title" class="' + CARD + '"><h2 id="import-retry-title" class="text-[15px] font-semibold">' + title + '</h2>' +
      '<p class="mt-1 text-[13px] text-muted-foreground">Reads the source again and brings only what isn\'t here yet. What was changed or deleted here stays that way.</p>' +
      '<form action="repo_import.html" class="mt-4 flex flex-col gap-4 max-w-xl"><input type="hidden" name="id" value="1"/><input type="hidden" name="state" value="running"/>' +
      '<div><label for="import-retry-token" class="block text-[12px] font-medium text-muted-foreground mb-1.5">Access token<span class="text-destructive ml-0.5" aria-hidden="true">*</span></label>' +
      '<input id="import-retry-token" type="password" required autocomplete="new-password" class="w-full bg-field border border-input rounded-md px-2.5 py-2 text-[13px] text-foreground focus:outline-hidden focus:border-ring"/>' +
      '<p class="mt-1 text-[12px] text-muted-foreground">The token of the import was deleted when it stopped. This one is kept only until the import ends.</p></div>' + tokenSteps('github', true) +
      (ask ? '<label class="border border-warning/40 bg-warning/10 rounded-md p-3 flex items-start gap-3 cursor-pointer"><input type="checkbox" required class="mt-0.5 h-4 w-4 accent-ring"/><span><span class="block text-[13.5px] font-medium">The source is private: publish it here anyway</span><span class="mt-0.5 block text-[12.5px] text-muted-foreground">Everyone who can open this site will be able to read malith/cloudzilla and its packages.</span></span></label>' : '') +
      '<div><button type="submit" class="' + BTN + 'bg-primary text-primary-foreground hover:bg-primary/90 h-9 px-4 text-sm">' + title + '</button></div></form></section>';
  }
  function list(id, title, note, items) {
    return '<section aria-labelledby="' + id + '" class="' + CARD + '"><h2 id="' + id + '" class="text-[15px] font-semibold">' + title + '</h2>' +
      (note ? '<p class="mt-1 text-[13px] text-muted-foreground">' + note + '</p>' : '') + '<ul class="mt-3 divide-y divide-border text-[13px]">' +
      items.map(function (it) {
        return '<li class="py-2 flex flex-col gap-0.5 sm:flex-row sm:gap-4"><span class="sm:w-48 shrink-0 font-medium wrap-anywhere">' +
          (it[2] ? '<a href="#" class="underline underline-offset-2">' + it[0] + '</a>' : it[0]) + (it[3] ? ' <span class="font-normal text-muted-foreground tabular-nums">×' + it[3] + '</span>' : '') + '</span><span class="min-w-0 text-muted-foreground wrap-anywhere">' + it[1] + '</span></li>';
      }).join('') + '</ul></section>';
  }
  var leftOut = list('import-left-title', 'Left out on purpose', "These have no place here, so a retry doesn't bring them.", [['17 comments', 'Internal notes are for members of the source project.'], ['1 wiki page', "Only Markdown pages are shown here. The file is in the wiki's history."], ['3 packages', "npm packages aren't imported."]]);
  var ALL = KINDS.length + 1;
  var ends = line('It ends by itself after 7 days. What has arrived stays.', 'text-[12.5px] ' + MUTED);
  var STATES = {
    queued: { mood: 'waiting', title: 'Waiting for other imports to finish', note: line('It starts by itself.'), at: 0, queued: true, running: true },
    copying: { mood: 'busy', title: 'Copying the code', at: 0, progress: 'Receiving objects: 63% (2635/4182)', running: true },
    running: { mood: 'busy', title: 'Importing pull requests', at: 4, repo: true, running: true },
    waiting: { mood: 'waiting', title: 'Waiting for GitHub until <time>14:32 UTC</time>', note: line('It limits how much can be read in an hour. The import goes on by itself.'), at: 5, repo: true, running: true },
    paused: { mood: 'paused', title: 'The import is paused', note: line('GitHub refused the token.', 'text-[13px]') + ends, at: 5, stopped: true, repo: true, more: retry('Continue the import') },
    private: { mood: 'paused', title: 'The import is paused', note: line('The source is private and the repository here is set to public. Confirm that to continue.', 'text-[13px]') + ends, at: 0, stopped: true, isPublic: true, more: retry('Continue the import', true) },
    cancelled: { mood: 'stopped', title: 'The import was cancelled', note: line('What had arrived was kept.'), at: 7, stopped: true, repo: true, more: retry('Continue the import') },
    done: { mood: 'done', title: 'Import complete', at: ALL, repo: true, more: leftOut },
    report: { mood: 'partly', title: "Import complete, but 16 things didn't arrive", note: line('The list is below, with links to the source.'), at: ALL, repo: true, missing: { 'Issues': 1, 'Release files': 1, 'Image tags': 1 },
      more: retry('Fetch what is missing') + list('import-missing-title', "What didn't arrive", '', [['Issue #214', "It couldn't be saved here.", true], ['Release file', "cloudzilla-linux-arm64.tar.gz: It couldn't be fetched.", true],
        ['Image', "An image couldn't be fetched, so it still links to the source.", true, 12], ['Image tag cloudzilla/runner:v0.9', 'It, or a part of it, is missing at the source.', true], ['Package old-tools', 'malith/old-tools is in use here.', true]]) + leftOut },
    failed: { mood: 'failed', title: 'The import failed', note: line("GitHub has no such repository, or the token can't read it.", 'text-[13px]') },
    warning: { mood: 'partly', title: 'Import complete', note: line("Git LFS: 1 of 12 objects couldn't be fetched from the source.", 'text-[13px] text-destructive'), at: 1, repo: true, codeOnly: true }
  };

  function draw(st) {
    var cancel = st.running || st.mood === 'paused';
    $('state-form').hidden = true;
    $('state-status').hidden = false;
    $('state-status').innerHTML = '<section class="mb-6 flex flex-wrap items-start justify-between gap-4"><div class="min-w-0"><p class="mb-1 text-[12.5px]"><a href="my_repositories.html?imports=running" class="text-muted-foreground hover:text-foreground hover:underline">← Your repositories</a></p>' +
      '<h1 class="text-2xl font-semibold tracking-tight">' + (st.running ? 'Importing' : 'Import of') + ' <span class="wrap-anywhere">malith/cloudzilla</span></h1></div>' +
      (cancel ? '<a href="repo_import.html?id=1&state=cancelled" class="' + OUTLINE + '">Cancel import</a>' : '') + '</section>' +
      '<div class="grid grid-cols-[minmax(0,1fr)] items-start gap-6 lg:grid-cols-[minmax(0,1fr)_280px]"><div class="flex flex-col gap-6 min-w-0">' + panel(st) + (st.more || '') + '</div>' + facts(st) + '</div>';
  }

  function play() {
    var code = function (progress) { return { mood: 'busy', title: 'Copying the code', note: line(progress, 'break-all font-mono text-[12.5px] ' + MUTED), at: 0, codeOnly: true, running: true }; };
    var frames = [{ mood: 'waiting', title: 'Waiting for other imports to finish', note: line('It starts by itself.'), at: 0, queued: true, codeOnly: true, running: true },
      code('Enumerating objects: 4182, done.'), code('Receiving objects: 63% (2635/4182)'), code('Resolving deltas: 100% (1904/1904), done.')];
    var i = 0;
    (function next() {
      if (i === frames.length) { location.href = 'repo.html'; return; }
      draw(frames[i++]);
      setTimeout(next, 1200);
    })();
  }

  form.addEventListener('submit', function (e) {
    e.preventDefault();
    location.href = 'repo_import.html?id=1' + (more.some(function (c) { return c.checked && !c.disabled; }) ? '&state=running' : '');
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
  if (q.get('id')) { if (q.get('state')) draw(STATES[q.get('state')]); else play(); }
})();
