/* Revert and Cherry-pick on commit.html and a merged pr.html, and the dialog they open.
 * Mock-only states: ?apply=revert|pick|merge|private|conflict|empty opens the dialog in that state. */
(function () {
  var onPull = /\/pr(\.html)?$/.test(location.pathname);
  var at = new URLSearchParams(location.search).get('apply');
  var BTN = 'inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-md font-medium transition-colors disabled:pointer-events-none disabled:border-transparent disabled:bg-muted disabled:text-muted-foreground ';
  var OUTLINE = BTN + 'border border-input bg-card hover:bg-accent h-9 px-4 text-sm';
  var LABEL = 'block text-[12px] font-medium text-muted-foreground mb-1.5';
  var INPUT = 'flex h-9 w-full rounded-md border border-input bg-field px-3 py-1 text-sm shadow-xs';
  var mono = function (s) { return '<span class="font-mono text-foreground">' + s + '</span>'; };

  var KINDS = {
    pull: {
      title: 'Revert #341', about: 'Opens a pull request that undoes #341 on ' + mono('main') + '. Nothing changes there until you merge it.',
      name: 'Revert "Add OAuth scopes to access tokens"', body: 'Reverts #341', branch: 'revert-pull-341'
    },
    revert: {
      title: 'Revert commit 96a6f51', about: 'Opens a pull request that undoes this commit. Nothing changes on the branch until you merge it.',
      into: 'Revert on', branches: ['main', 'release/0.14'], name: 'Revert "feat(security): private-repo visibility + transport + UI polish (#29)"',
      body: 'Reverts commit 96a6f51c3e0b8d47a2f19e5c7b4d6a80f3e12c95', branch: 'revert-96a6f51'
    },
    pick: {
      title: 'Cherry-pick commit 96a6f51', about: 'Opens a pull request that adds a copy of this commit to another branch. malith stays its author.',
      into: 'Add to', branches: ['', 'release/0.14', 'release/0.13', 'daisy/oauth-scopes'], name: 'feat(security): private-repo visibility + transport + UI polish (#29)',
      body: 'Cherry-picks commit 96a6f51c3e0b8d47a2f19e5c7b4d6a80f3e12c95', branch: 'cherry-pick-96a6f51'
    }
  };
  var note = function (text) { return '<p class="rounded-md border border-border bg-muted/40 px-3 py-2 text-[13px] text-muted-foreground wrap-anywhere">' + text + '</p>'; };
  var refusal = function (title, rest) { return '<div role="alert" class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-[13px] text-destructive"><p class="font-medium wrap-anywhere">' + title + '</p>' + (rest || '') + '</div>'; };
  var NOTES = {
    merge: note('This is a merge commit. Everything it merged is undone, compared with its first parent ' + mono('7e1d4b9') + '.'),
    private: note('This commit is private. The new branch and the pull request are private too: only the people invited to it see them.')
  };
  var ERRORS = {
    conflict: refusal('2 files conflict with newer changes on main. Nothing was created.',
      '<ul class="mt-1.5 flex flex-col gap-0.5 font-mono text-[12px] wrap-anywhere"><li>internal/service/repo_service.go</li><li>docs/git-transport.md</li></ul>' +
      '<details class="mt-2 text-foreground"><summary class="cursor-pointer text-[12px]">Do it on your machine</summary><div class="mt-1.5 min-w-0 rounded-md border border-border bg-muted/40"><div class="flex items-center gap-2 border-b border-border py-1 pl-3 pr-1"><span class="min-w-0 flex-1 text-[12px] font-medium">Commands</span><button type="button" class="h-7 min-w-[5.5rem] px-2 inline-flex items-center justify-center gap-1.5 rounded-md border border-input bg-card text-[12px] font-medium text-muted-foreground hover:bg-accent"><svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" aria-hidden="true"><rect x="9" y="9" width="13" height="13" rx="2"></rect><path d="M5 15H4a2 2 0 01-2-2V4a2 2 0 012-2h9a2 2 0 012 2v1"></path></svg>Copy</button></div><pre class="whitespace-pre-wrap [overflow-wrap:anywhere] px-3 py-2.5 font-mono text-[12px] leading-relaxed">git fetch origin\ngit switch -c ' + (onPull ? 'revert-pull-341' : 'revert-96a6f51') + ' origin/main\ngit revert ' + (onPull ? '3f9a1c27b0e4' : '96a6f51c3e0b') + '</pre></div></details>'),
    empty: refusal('The branch no longer has this change.')
  };

  var dialog = document.createElement('dialog');
  dialog.id = 'apply-commit-dialog';
  dialog.className = 'rounded-lg border border-border bg-popover text-popover-foreground p-0 w-[480px] max-w-[calc(100vw-2rem)] max-h-[calc(100dvh-2rem)] overflow-y-auto mt-[28vh] mb-auto translate-y-[min(0px,calc(100dvh-28vh-1rem-100%))] backdrop:bg-scrim backdrop:backdrop-blur-xs open:animate-in';
  dialog.setAttribute('aria-labelledby', 'apply-commit-dialog-title');
  document.body.appendChild(dialog);

  function open(kind, state) {
    var k = KINDS[kind];
    dialog.innerHTML = '<form method="dialog">' +
      '<div class="sticky top-0 z-10 bg-popover flex flex-col gap-1 p-5 border-b border-border"><h2 id="apply-commit-dialog-title" class="text-base font-semibold leading-tight">' + k.title + '</h2><p class="text-[13px] text-muted-foreground leading-snug">' + k.about + '</p></div>' +
      '<div class="p-5 text-sm"><div class="flex flex-col gap-4">' + (ERRORS[state] || '') + (NOTES[state] || '') +
      (k.branches ? '<div><label for="apply-into" class="' + LABEL + '">' + k.into + '</label><div class="relative"><select data-select-menu id="apply-into"' + (kind === 'pick' ? ' data-first-focus' : '') + ' required class="appearance-none flex h-9 w-full rounded-md border border-input bg-field pl-3 pr-8 py-1 text-sm shadow-xs">' + k.branches.map(function (b) { return '<option value="' + b + '">' + (b || 'Choose a branch') + '</option>'; }).join('') + '</select><svg class="absolute right-2.5 top-1/2 -translate-y-1/2 pointer-events-none text-muted-foreground" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><path d="M7 10l5 5 5-5"></path></svg></div></div>' : '') +
      '<div><label for="apply-title" class="' + LABEL + '">Title</label><input id="apply-title" required maxlength="256" autocomplete="off" class="' + INPUT + '"></div>' +
      '<div><label for="apply-body" class="' + LABEL + '">Description</label><textarea id="apply-body" rows="3" class="' + INPUT.replace('h-9', 'min-h-20').replace('py-1', 'py-2') + '"></textarea></div>' +
      '<div><label for="apply-branch" class="' + LABEL + '">New branch</label><input id="apply-branch" required autocomplete="off" class="' + INPUT + ' font-mono"></div>' +
      '<label class="flex cursor-pointer items-center justify-between gap-4"><span class="text-sm font-medium text-foreground">Open as a draft</span><span class="relative inline-flex h-5 w-9 shrink-0 items-center"><input type="checkbox" role="switch" class="peer sr-only"><span aria-hidden="true" class="absolute inset-0 rounded-full border border-border bg-muted transition-colors peer-checked:bg-success peer-checked:border-success peer-focus-visible:outline-solid peer-focus-visible:outline-2 peer-focus-visible:outline-ring peer-focus-visible:outline-offset-2"></span><span aria-hidden="true" class="absolute left-0.5 h-3.5 w-3.5 rounded-full bg-muted-foreground transition-transform peer-checked:bg-background peer-checked:translate-x-4"></span></span></label>' +
      '</div></div>' +
      '<div class="sticky bottom-0 z-10 bg-popover flex items-center justify-end gap-2 p-5 border-t border-border"><button type="button" data-cancel class="' + OUTLINE + '">Cancel</button><button type="submit" class="' + BTN + 'bg-primary text-primary-foreground hover:bg-primary/90 h-9 px-4 text-sm">Create pull request</button></div></form>';
    dialog.querySelector('#apply-title').value = k.name;
    dialog.querySelector('#apply-body').value = k.body;
    dialog.querySelector('#apply-branch').value = k.branch;
    dialog.querySelector('[data-cancel]').onclick = function () { dialog.close(); };
    dialog.querySelector('form').onsubmit = function () { location.href = 'pr.html'; return false; };
    dialog.showModal();
    dialog.querySelector('[data-first-focus], #apply-title').focus({ preventScroll: true });
  }

  document.addEventListener('click', function (e) {
    var b = e.target.closest('[data-apply]');
    if (!b) return;
    var menu = b.closest('details');
    if (menu) menu.open = false;
    open(b.dataset.apply);
  });
  if (at) open(onPull ? 'pull' : at === 'pick' || at === 'private' ? 'pick' : 'revert', at);
})();
