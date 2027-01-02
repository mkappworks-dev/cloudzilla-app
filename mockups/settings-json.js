(function () {
  var OUTLINE = 'inline-flex items-center justify-center gap-1.5 rounded-md font-medium transition-colors border border-input bg-card hover:bg-accent hover:text-accent-foreground h-9 px-4 text-sm';
  var PRIMARY = 'inline-flex items-center justify-center gap-1.5 rounded-md font-medium transition-colors disabled:pointer-events-none disabled:border-transparent disabled:bg-muted disabled:text-muted-foreground bg-primary text-primary-foreground hover:bg-primary/90 h-9 px-4 text-sm';
  var CHIP = 'inline-flex shrink-0 items-center h-[22px] px-2 rounded-full border text-[12px] font-medium ';
  var TONES = {
    New: CHIP + 'border-success/40 text-success',
    Changed: CHIP + 'border-warning/40 text-warning',
    Unchanged: CHIP + 'border-border text-muted-foreground',
    'Not in file': CHIP + 'border-border text-muted-foreground',
    Removed: CHIP + 'border-destructive/40 text-destructive',
  };
  var RULES = [
    ['main', 'Changed', ['Required reviews: 1 → 2', 'Signed commits: off → on']],
    ['develop', 'New', ['Pull request required', 'Force push blocked', '1 required review']],
    ['hotfix/*', 'New', ['Force push blocked', 'Push: ada'], 'There is no team cloudzilla/on-call here. The rule is added without it.'],
    ['docs/*', 'New', ['Force push blocked', 'Push: nobody'], ['There is no user bea here. The rule is added without that user.', 'Nobody is on the push list, so every push is refused.']],
    ['release/*', 'Not in file', [], '', 'The branches it covers lose this protection.'],
  ];
  var SCOPES = {
    branches: {
      title: 'Import branch rules',
      file: 'cloudzilla-branch-rules.json',
      hint: 'A JSON file exported from Branch protection, or a whole settings file. Only its branch rules are used. Up to 1 MB.',
      groups: [['Branch rules', RULES]],
      apply: 'Apply 4 rules',
      replace: 'Apply 4, remove 1',
      done: '4 branch rules imported',
    },
    repo: {
      title: 'Import settings',
      file: 'cloudzilla-settings.json',
      hint: 'A JSON file from Export settings, on this or another repository. Up to 1 MB.',
      groups: [
        ['Features', [['Wiki', 'Changed', ['On → off']], ['Issues, discussions, projects', 'Unchanged', []]]],
        ['Pull requests', [['Merge methods', 'Changed', ['Merge commit: on → off']]]],
        ['Labels', [['needs-design', 'New', []], ['bug', 'Changed', ['Color: #d73a4a → #b91c1c']], ['good first issue', 'Not in file', [], '', 'It comes off its issues, pull requests and discussions.']]],
        ['Branch rules', RULES],
        ['Tag rules', [
          ['v*', 'New', ['Create: cloudzilla/release-managers', 'Move or delete: nobody', 'Workflows create']],
          ['v1.*', 'New', ['Create: everyone with write access', 'Move or delete: nobody'], 'The rule v* comes first and also covers every tag this one names, so this rule never applies.'],
        ]],
        ['Push rules', [
          ['Largest file size', 'Changed', ['no limit → 50 MB']],
          ['Protected paths', 'Changed', ['none → .cloudzilla/**']],
          ['Who can change protected paths', 'Unchanged', [], ['There is no user bea here. The list is saved without that user.', 'Nobody is on the list, so nobody can change a protected path.']],
          ['Commit message pattern', 'Unchanged', []],
          ['Admins bypass', 'Unchanged', []],
        ]],
        ['Environments', [['production', 'New', ['1 reviewer: ada', 'Wait 10 minutes', 'Branches: main']], ['staging', 'Not in file', [], '', 'Its 2 secrets are deleted. Deployments waiting for it are cancelled.']]],
        ['Contributions', [
          ['Open pull requests', 'Changed', ['everyone who can read → write access and approved contributors']],
          ['Open issues', 'Unchanged', []],
          ['Start discussions', 'Unchanged', []],
          ['Comment and react', 'Unchanged', []],
          ['Approved contributors', 'Changed', ['nobody → ada-silva'], 'There is no user bea here. The list is saved without that user.'],
        ]],
      ],
      apply: 'Apply 15 changes',
      replace: 'Apply 15, remove 3',
      done: '15 settings imported',
    },
  };

  var dialog = document.createElement('dialog');
  dialog.id = 'settings-json-dialog';
  dialog.setAttribute('aria-labelledby', 'settings-json-title');
  dialog.className = 'rounded-lg border border-border bg-popover text-popover-foreground p-0 w-[620px] max-w-[calc(100vw-2rem)] max-h-[calc(100dvh-2rem)] overflow-y-auto m-auto backdrop:bg-scrim backdrop:backdrop-blur-xs';
  document.body.appendChild(dialog);

  var scope = 'branches';
  var step = 'choose';

  function listed() {
    return step === 'preview' || step === 'stale' || step === 'same';
  }

  function row(item, replacing) {
    var removed = item[1] === 'Not in file' && replacing;
    var status = removed ? 'Removed' : step === 'same' ? 'Unchanged' : item[1];
    var details = step === 'same' ? [] : item[2];
    var warnings = step === 'same' ? [] : [].concat((removed ? item[4] : item[3]) || []);
    return '<li class="flex items-start justify-between gap-3 px-3 py-2.5"><div class="min-w-0">' +
      '<p class="text-sm font-medium wrap-anywhere">' + item[0] + '</p>' +
      (details.length ? '<p class="mt-0.5 text-[12px] wrap-anywhere text-muted-foreground">' + details.join(' · ') + '</p>' : '') +
      warnings.map(function (w) { return '<p class="mt-0.5 text-[12px] wrap-anywhere ' + (removed ? 'text-destructive' : 'text-warning') + '">' + w + '</p>'; }).join('') +
      '</div><span class="' + TONES[status] + '">' + status + '</span></li>';
  }

  function groups(replacing) {
    return SCOPES[scope].groups.map(function (g) {
      return '<section><h3 class="mb-1.5 text-[12px] font-medium text-muted-foreground">' + g[0] + '</h3>' +
        '<ul class="divide-y divide-border rounded-md border border-border bg-card">' +
        g[1].map(function (item) { return row(item, replacing); }).join('') + '</ul></section>';
    }).join('');
  }

  function choose() {
    var s = SCOPES[scope];
    return (step === 'error'
      ? '<div role="alert" class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm text-destructive"><p class="font-medium">' + s.file + ' can\'t be imported</p>' +
        '<p class="mt-0.5 text-[13px]">Line 14: branch_rules[0].require_review_count must be 0 or more. Nothing was changed.</p></div>'
      : '') +
      '<div data-drop class="rounded-md border border-dashed border-border bg-muted/30 px-4 py-8 text-center">' +
      '<input type="file" accept=".json,application/json" class="sr-only" tabindex="-1" aria-hidden="true" />' +
      '<p class="text-[13px] text-muted-foreground">Drop a JSON file here, or</p>' +
      '<button type="button" data-pick class="' + OUTLINE + ' mt-2">Choose file</button></div>' +
      '<p class="text-[12px] text-muted-foreground">' + s.hint + ' You see every change before anything is applied.</p>';
  }

  function preview() {
    var s = SCOPES[scope];
    return (step === 'stale'
      ? '<div role="alert" class="rounded-md border border-warning/40 bg-warning/10 px-3 py-2 text-sm text-warning"><p class="font-medium">The settings changed since this preview</p>' +
        '<p class="mt-0.5 text-[13px]">Nothing was applied. Check the new list, then apply it.</p></div>'
      : '') +
      '<div class="flex flex-wrap items-center justify-between gap-2"><p class="min-w-0 font-mono text-[13px] wrap-anywhere">' + s.file + '</p>' +
      '<button type="button" data-back class="text-[13px] font-medium text-foreground underline underline-offset-4">Choose another file</button></div>' +
      (step === 'same'
        ? '<p role="status" class="rounded-md border border-border bg-muted/30 px-3 py-2 text-[13px] text-muted-foreground">Nothing to change. Applying this file would leave the repository as it is.</p>'
        : '') +
      '<div data-groups class="flex flex-col gap-4">' + groups(false) + '</div>' +
      '<label class="flex items-start gap-2 text-sm"><input type="checkbox" data-replace class="mt-0.5 h-4 w-4 accent-foreground" />' +
      '<span>Remove ' + (scope === 'branches' ? 'branch rules' : 'labels, branch rules, tag rules and environments') + ' that are not in the file' +
      '<span class="block text-xs text-muted-foreground">Off, they stay as they are.</span></span></label>';
  }

  function draw() {
    var s = SCOPES[scope];
    dialog.innerHTML = '<div class="sticky top-0 z-10 border-b border-border bg-popover p-5">' +
      '<h2 id="settings-json-title" class="text-base font-semibold leading-tight">' + s.title + '</h2></div>' +
      '<div class="flex flex-col gap-4 p-5">' + (listed() ? preview() : choose()) + '</div>' +
      '<div class="sticky bottom-0 z-10 flex items-center justify-end gap-2 border-t border-border bg-popover p-5">' +
      '<button type="button" data-close class="' + OUTLINE + '">Cancel</button>' +
      (listed() ? '<button type="button" data-apply' + (step === 'same' ? ' disabled' : '') + ' class="' + PRIMARY + '">' + (step === 'same' ? 'Apply' : s.apply) + '</button>' : '') + '</div>';
  }

  function show(name) {
    var parts = name.split('-');
    dialog.close();
    if (parts.length === 2) {
      scope = parts[0];
      step = parts[1];
      draw();
      dialog.showModal();
    }
    document.querySelectorAll('[data-json-state]').forEach(function (b) {
      b.setAttribute('aria-pressed', String(b.dataset.jsonState === name));
    });
    document.dispatchEvent(new CustomEvent('mock:state'));
  }

  function download(name, body) {
    var a = document.createElement('a');
    a.href = URL.createObjectURL(new Blob([JSON.stringify(body, null, 2) + '\n'], { type: 'application/json' }));
    a.download = name;
    a.click();
    URL.revokeObjectURL(a.href);
    window.czToast(name + ' downloaded');
  }

  function rule(values) {
    return Object.assign({
      pattern: '', require_review_count: 0, require_status_checks: [], block_force_push: true, require_pull_request: false,
      ignore_stale_approvals: true, require_resolved_threads: false, require_signed_commits: false, require_code_owner_review: false,
      allow_admin_bypass: false, merge_queue: false, merge_queue_builds: 3, merge_queue_timeout_minutes: 60,
      restrict_pushes: false, push_allowlist: [], restrict_merges: false, merge_allowlist: [],
    }, values);
  }

  var branchRules = [
    rule({ pattern: 'main', require_pull_request: true, require_review_count: 1, require_status_checks: ['ci/build', 'ci/test'], merge_queue: true }),
    rule({ pattern: 'release/*', require_review_count: 2, require_resolved_threads: true, require_signed_commits: true, require_code_owner_review: true, allow_admin_bypass: true, restrict_pushes: true, push_allowlist: ['ada', 'cloudzilla/release-managers'], restrict_merges: true, merge_allowlist: ['cloudzilla/core'] }),
  ];

  dialog.addEventListener('click', function (e) {
    var is = function (sel) { return e.target.closest(sel); };
    if (is('[data-pick]')) dialog.querySelector('input[type=file]').click();
    else if (is('[data-back]')) show(scope + '-choose');
    else if (is('[data-close]')) show('closed');
    else if (is('[data-apply]')) {
      show('closed');
      window.czToast(SCOPES[scope].done);
    }
  });
  dialog.addEventListener('change', function (e) {
    if (e.target.matches('input[type=file]') && e.target.files.length) show(scope + '-preview');
    if (e.target.matches('[data-replace]')) {
      dialog.querySelector('[data-groups]').innerHTML = groups(e.target.checked);
      dialog.querySelector('[data-apply]').textContent = SCOPES[scope][e.target.checked ? 'replace' : 'apply'];
    }
  });
  dialog.addEventListener('dragover', function (e) { e.preventDefault(); });
  dialog.addEventListener('drop', function (e) {
    e.preventDefault();
    if (e.target.closest('[data-drop]')) show(scope + '-preview');
  });
  dialog.addEventListener('cancel', function (e) {
    e.preventDefault();
    show('closed');
  });

  document.addEventListener('click', function (e) {
    var open = e.target.closest('[data-json-import]');
    var out = e.target.closest('[data-json-export]');
    var state = e.target.closest('[data-json-state]');
    if (open) show(open.dataset.jsonImport + '-choose');
    if (state) show(state.dataset.jsonState);
    if (out && out.dataset.jsonExport === 'branches') download('cloudzilla-branch-rules.json', { version: 1, branch_rules: branchRules });
    if (out && out.dataset.jsonExport === 'repo') {
      download('cloudzilla-settings.json', {
        version: 1,
        features: { issues: true, discussions: true, projects: true, wiki: true },
        pull_requests: { allow_fast_forward: true, allow_merge_commit: true, allow_squash_merge: true, allow_rebase_merge: false, delete_branch_on_merge: true },
        labels: [{ name: 'bug', color: '#d73a4a', description: 'Something is not working' }],
        branch_rules: branchRules,
        tag_rules: [{ pattern: 'v*', restrict_creation: true, create_allowlist: ['cloudzilla/release-managers'], allow_workflows: true, move_allowlist: [], allow_admin_bypass: false }],
        push_rules: { max_file_bytes: 52428800, protected_paths: ['.cloudzilla/**'], allowlist: ['cloudzilla/platform'], commit_message_pattern: '', allow_admin_bypass: false },
        environments: [{ name: 'production', wait_minutes: 10, require_review: true, reviewers: ['ada'], block_self_approval: true, allow_admin_bypass: false, restrict_refs: true, branch_patterns: ['main'], tag_patterns: [] }],
        contributions: { pull_requests: 'approved', issues: 'everyone', discussions: 'writers', comments: 'everyone', approved_contributors: ['ada'] },
      });
    }
  });

  show(new URLSearchParams(location.search).get('json') || 'closed');
})();
