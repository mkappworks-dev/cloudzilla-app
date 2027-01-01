/* Deleting an issue, a pull request or a discussion, and asking for it.
 *
 * Mock only: ?deletion=waiting (an administrator sees a request), author, asked, declined (as the author) and reader (also
 * the author where the setting is "Administrators only"); &dialog=delete|request|decline opens that dialog;
 * &pull=stacked|merged picks what the dialog of a pull request warns about; &typed=wrong shows the mismatch.
 * On the lists, ?selected=1&dialog=delete opens the dialog for several; &pull=stacked|merged adds its warning, and
 * &failed=1 shows what is told when one of them couldn't be deleted. */
(function () {
  var q = new URLSearchParams(location.search), state = q.get('deletion') || 'admin', pull = q.get('pull') || 'open';
  var page = location.pathname.split('/').pop().replace(/\.html$/, '');
  var ITEMS = {
    issue_detail: { kind: 'issue', n: 214, title: 'SSH host key rotation breaks existing client fingerprints', list: 'issues.html', author: 'yumi' },
    pr: { kind: 'pull request', n: 341, title: 'Add OAuth scopes to access tokens', list: 'pulls.html', author: 'daisy' },
    discussion_detail: { kind: 'discussion', n: 42, title: 'RFC: Should we add OpenTelemetry tracing to the git transport layer?', list: 'discussions.html', author: 'malith' }
  };
  var BTN = 'inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-md font-medium transition-colors ';
  var OUTLINE = 'border border-input bg-card hover:bg-accent hover:text-accent-foreground ';
  var DANGER_OUTLINE = 'border border-destructive/40 bg-card text-destructive hover:bg-destructive/10 hover:border-destructive ';
  var DANGER = 'bg-destructive-fill text-destructive-fill-foreground hover:bg-destructive-fill/90 ';
  var PRIMARY = 'bg-primary text-primary-foreground hover:bg-primary/90 ';
  var INPUT = 'w-full bg-field border border-input rounded-md px-3 py-2 text-[13px] text-foreground placeholder:text-muted-foreground focus:outline-hidden focus:border-ring aria-invalid:border-destructive ';
  var LABEL = 'block text-[12px] font-medium text-muted-foreground mb-1.5';
  var TRASH = '<svg class="shrink-0" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false"><path d="M3 6h18M8 6V4h8v2M19 6l-1 14H6L5 6M10 11v5M14 11v5"></path></svg>';
  var CLOCK = '<svg class="mt-0.5 shrink-0" width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" aria-hidden="true" focusable="false"><circle cx="12" cy="12" r="9"></circle><path d="M12 7v5l3 2"></path></svg>';

  function dialog(id, title, intro, body, foot, danger) {
    document.body.insertAdjacentHTML('beforeend',
      '<dialog id="' + id + '" class="rounded-lg border border-border bg-popover text-popover-foreground p-0 w-[480px] max-w-[calc(100vw-2rem)] max-h-[calc(100dvh-2rem)] overflow-y-auto mt-[14vh] mb-auto translate-y-[min(0px,calc(100dvh-14vh-1rem-100%))] backdrop:bg-scrim backdrop:backdrop-blur-xs" aria-labelledby="' + id + '-title">' +
      '<form onsubmit="return false"><div class="sticky top-0 z-10 bg-popover flex flex-col gap-1 p-5 border-b border-border"><h2 id="' + id + '-title" class="text-base font-semibold leading-tight">' + (danger ? '<span class="text-destructive">' + title + '</span>' : title) + '</h2>' +
      '<p class="text-[13px] text-muted-foreground leading-snug wrap-anywhere">' + intro + '</p></div><div class="flex flex-col gap-4 p-5 text-[13px]">' + body + '</div>' +
      '<div class="sticky bottom-0 z-10 bg-popover flex items-center justify-end gap-2 p-5 border-t border-border"><button type="button" data-close class="' + BTN + OUTLINE + 'h-9 px-4 text-sm">Cancel</button>' + foot + '</div></form></dialog>');
    var d = document.getElementById(id);
    d.querySelector('[data-close]').addEventListener('click', function () { d.close(); });
    return d;
  }
  function submit(label, look) { return '<button type="submit" class="' + BTN + look + 'h-9 px-4 text-sm">' + label + '</button>'; }
  function list(items) {
    return '<ul class="list-disc space-y-1 pl-4 text-muted-foreground marker:text-muted-foreground/60">' + items.map(function (i) { return '<li>' + i + '</li>'; }).join('') + '</ul>';
  }
  function part(title, items) { return '<div><h3 class="mb-1.5 font-medium text-foreground">' + title + '</h3>' + list(items) + '</div>'; }
  function typed(id, what, value) {
    return '<div><label for="' + id + '" class="' + LABEL + '">Type <span class="font-mono text-foreground">' + value + '</span>' + what + ' to confirm <span class="text-destructive" aria-hidden="true">*</span></label>' +
      '<input id="' + id + '" inputmode="numeric" required autocomplete="off" aria-describedby="' + id + '-mismatch" class="' + INPUT + 'font-mono" />' +
      '<p id="' + id + '-mismatch" hidden class="mt-1 text-[12px] text-destructive">Doesn’t match ' + value + '</p></div>';
  }
  function confirmed(d, value, label, done) {
    var input = d.querySelector('input'), note = d.querySelector('[id$=-mismatch]');
    function check() {
      var ok = input.value.trim().replace(/^#/, '') === String(value);
      note.hidden = ok || !input.value;
      input.setAttribute('aria-invalid', String(!note.hidden));
      return ok;
    }
    input.addEventListener('change', check);
    input.addEventListener('input', function () { if (!note.hidden) check(); });
    d.querySelector('form').addEventListener('submit', function () {
      if (!check()) { input.focus(); return; }
      window.CzIdentity.ask(label, function () { d.close(); done(); });
    });
    if (q.get('typed') === 'wrong') { input.value = '241'; check(); }
  }
  var UNREACHED = part('What this can’t reach', ['Emails and webhook messages already sent', 'Backups, forks and clones']);

  function deleteDialog(it) {
    var isPull = it.kind === 'pull request', merged = isPull && pull === 'merged', goes = ['The text, comments, reactions and images', 'Its notifications, feed entries and project cards'];
    if (it.kind === 'discussion') goes[1] = 'Its notifications and feed entries';
    if (isPull) goes = ['The text, comments, reviews and images', 'Its workflow runs, with logs and artifacts', 'Its notifications, feed entries and project cards'];
    var stays = [];
    if (merged) stays.push('Its commits on <span class="font-mono text-foreground">main</span>', 'The merge commit and who approved it, in the audit log');
    if (isPull) stays.push('The branch <span class="font-mono text-foreground">daisy/oauth-scopes</span>');
    stays.push('Its number. A new ' + it.kind + ' never gets #' + it.n + '.');
    var warn = isPull && pull === 'stacked' ? '<p class="rounded-md border border-warning/30 bg-warning/10 p-3 text-foreground">#342 is stacked on this pull request. It moves to <span class="font-mono">daisy/scopes-table</span> and is rebased without these commits.</p>' : '';
    if (merged) warn = '<p class="rounded-md border border-warning/30 bg-warning/10 p-3 text-foreground">This pull request is merged. Its reviews and discussion are the record of why the code changed, and they go too.</p>';
    var d = dialog('delete-item-dialog', 'Delete this ' + it.kind + ' for good?', '<strong class="text-foreground">' + it.title + '</strong> <span class="font-mono">#' + it.n + '</span>. This can’t be undone.',
      warn + part('What goes', goes) + part('What stays', stays) + UNREACHED + typed('delete-item-number', '', it.n), submit('Delete ' + it.kind, DANGER), true);
    confirmed(d, it.n, 'Delete ' + it.kind, function () { location.href = 'deleted.html?as=admin&kind=' + encodeURIComponent(it.kind); });
    return d;
  }
  function requestDialog(it) {
    var d = dialog('request-deletion-dialog', 'Request deletion', 'An administrator decides. Until then this ' + it.kind + ' stays visible to everyone who can see it now.',
      '<p class="rounded-md border border-warning/30 bg-warning/10 p-3 text-foreground">If it holds something private, edit it out of the title and text now, and delete your comments.</p>' +
      '<div><label for="request-reason" class="' + LABEL + '">Reason (optional)</label><textarea id="request-reason" rows="3" maxlength="500" class="' + INPUT + 'min-h-[80px]" aria-describedby="request-reason-help"></textarea>' +
      '<p id="request-reason-help" class="mt-1 text-[12px] text-muted-foreground">Only administrators see it. You can ask once for each ' + it.kind + '.</p></div>', submit('Request deletion', PRIMARY));
    d.querySelector('form').addEventListener('submit', function () { location.search = '?deletion=asked'; });
    return d;
  }
  function declineDialog(name, n) {
    var d = dialog('decline-deletion-dialog', 'Decline this request?', name + ' can’t ask again for #' + n + '. You can still delete it later.',
      '<div><label for="decline-answer" class="' + LABEL + '">Answer to ' + name + ' (optional)</label><textarea id="decline-answer" rows="3" maxlength="500" class="' + INPUT + 'min-h-[80px]"></textarea></div>', submit('Decline request', PRIMARY));
    d.querySelector('form').addEventListener('submit', function () { d.close(); d.dispatchEvent(new Event('declined')); window.czToast('Request declined'); });
    return d;
  }
  function failures(picked, rows, noun) {
    var n = picked.length - 1, d = dialog('delete-several-dialog', '1 ' + noun + ' couldn’t be deleted', n + ' ' + noun + (n === 1 ? '' : 's') + ' deleted. Select the rest again to retry; the server’s log says what went wrong.',
      '<ul class="divide-y divide-border rounded-md border border-border" aria-label="Not deleted">' + rows.slice(0, rows.indexOf('</li>') + 5) + '</ul>', '');
    d.querySelector('[data-close]').textContent = 'Close';
    d.showModal();
  }
  function open(id) { return function () { document.getElementById(id).showModal(); }; }

  var it = ITEMS[page];
  if (it) {
    var admin = state === 'admin' || state === 'waiting';
    var side = document.querySelector('[aria-label="Notifications"]').parentElement;
    if (admin || state === 'author') {
      side.insertAdjacentHTML('beforeend', '<section aria-label="Delete"><button type="button" data-delete-open class="' + BTN + (admin ? DANGER_OUTLINE : OUTLINE) + 'h-8 w-full px-3 text-[13px]">' + (admin ? TRASH + 'Delete ' + it.kind : 'Request deletion') + '</button></section>');
      side.querySelector('[data-delete-open]').addEventListener('click', open(admin ? 'delete-item-dialog' : 'request-deletion-dialog'));
    }
    var note = {
      waiting: [it.author + ' asked to delete this ' + it.kind, 'I pasted a customer’s address into the logs. Please remove it.', '<button type="button" data-decline class="' + BTN + OUTLINE + 'h-8 px-3 text-[13px]">Decline</button><button type="button" data-approve class="' + BTN + DANGER_OUTLINE + 'h-8 px-3 text-[13px]">Delete ' + it.kind + '</button>', 'Only administrators and ' + it.author + ' see this.'],
      asked: ['You asked to delete this ' + it.kind, '', '<button type="button" data-withdraw class="' + BTN + OUTLINE + 'h-8 px-3 text-[13px]">Withdraw request</button>', 'Waiting for an administrator. Until then it stays visible. If it holds something private, edit it out now.'],
      declined: ['An administrator declined your request to delete this ' + it.kind, 'Others still use the workaround in the comments. I removed the address from your text.', '', 'You can’t ask again for this one.']
    }[state];
    if (note) {
      var grid = document.querySelector('aside[aria-label$=metadata]').closest('.grid.gap-y-4');
      grid.insertAdjacentHTML('beforebegin', '<section aria-label="Deletion request" class="mb-5 flex flex-wrap items-start gap-x-4 gap-y-3 rounded-md border border-border bg-muted/40 p-4 text-[13px]"><div class="flex min-w-0 flex-1 basis-72 gap-2.5"><span class="text-muted-foreground">' + CLOCK + '</span><div class="min-w-0"><p class="font-medium text-foreground">' + note[0] + '</p>' +
        (note[1] ? '<p class="mt-1 wrap-anywhere text-foreground">“' + note[1] + '”</p>' : '') + '<p class="mt-1 text-[12px] text-muted-foreground">' + note[3] + '</p></div></div>' + (note[2] ? '<div class="flex shrink-0 flex-wrap gap-2">' + note[2] + '</div>' : '') + '</section>');
      var box = document.querySelector('[aria-label="Deletion request"]');
      if (state === 'waiting') {
        box.querySelector('[data-approve]').addEventListener('click', open('delete-item-dialog'));
        box.querySelector('[data-decline]').addEventListener('click', open('decline-deletion-dialog'));
        declineDialog(it.author, it.n).addEventListener('declined', function () { box.remove(); });
      }
      if (state === 'asked') box.querySelector('[data-withdraw]').addEventListener('click', function () { box.remove(); window.czToast('Request withdrawn'); });
    }
    if (admin) deleteDialog(it);
    if (state === 'author') requestDialog(it);
  }

  var bar = document.querySelector('[data-bulk-bar]');
  if (bar) {
    var noun = page === 'pulls' ? 'pull request' : 'issue';
    bar.insertAdjacentHTML('beforeend', '<button type="button" data-bulk-delete class="' + BTN + DANGER_OUTLINE + 'h-7 px-2.5 text-[12px]">Delete</button>');
    var several = function () {
      var old = document.getElementById('delete-several-dialog');
      if (old) old.remove();
      var picked = Array.prototype.filter.call(document.querySelectorAll('[data-bulk-select] input[name=ids]:checked'), function (c) { return !c.closest('li').hidden; });
      var rows = picked.map(function (c) {
        var li = c.closest('li');
        return '<li class="flex gap-2 px-3 py-2"><span class="shrink-0 font-mono text-muted-foreground">' + li.querySelector('.font-mono').textContent.trim() + '</span><span class="min-w-0 wrap-anywhere">' + li.querySelector('a').innerHTML + '</span></li>';
      }).join('');
      var n = picked.length, what = n + ' ' + noun + (n === 1 ? '' : 's');
      var goes = noun === 'issue' ? ['Their text, comments, reactions and images', 'Their notifications, feed entries and project cards'] : ['Their text, comments, reviews and images', 'Their workflow runs, with logs and artifacts', 'Their notifications, feed entries and project cards'];
      var stays = (noun === 'issue' ? [] : ['Their branches, and merged commits']).concat('Their numbers. New ' + noun + 's never get them.');
      var warn = '';
      if (noun !== 'issue' && pull === 'stacked') warn = '#342 is stacked on this selection. It moves down and is rebased without these commits.';
      if (noun !== 'issue' && pull === 'merged') warn = '1 of these is merged. Its reviews and discussion are the record of why the code changed, and they go too.';
      if (warn) warn = '<p class="rounded-md border border-warning/30 bg-warning/10 p-3 text-foreground">' + warn + '</p>';
      if (q.get('failed') === '1') return failures(picked, rows, noun);
      var d = dialog('delete-several-dialog', 'Delete ' + what + ' for good?', 'This can’t be undone.',
        '<ul class="max-h-48 divide-y divide-border overflow-y-auto rounded-md border border-border" tabindex="0" aria-label="Selected ' + noun + 's">' + rows + '</ul>' + warn + part('What goes', goes) + part('What stays', stays) + UNREACHED + typed('delete-several-count', '', n), submit('Delete ' + what, DANGER), true);
      confirmed(d, n, 'Delete ' + what, function () { picked.forEach(function (c) { c.closest('li').remove(); }); window.czToast(what.charAt(0).toUpperCase() + what.slice(1) + ' deleted'); });
      d.showModal();
      d.querySelector('input').focus();
    };
    bar.querySelector('[data-bulk-delete]').addEventListener('click', several);
    if (q.get('dialog') === 'delete') setTimeout(several, 50);
  }

  document.querySelectorAll('[data-deletion-request]').forEach(function (li) {
    var name = li.dataset.by, n = Number(li.dataset.n);
    li.querySelector('[data-decline]').addEventListener('click', function () {
      var old = document.getElementById('decline-deletion-dialog');
      if (old) old.remove();
      var d = declineDialog(name, n);
      d.addEventListener('declined', function () { li.remove(); });
      d.showModal();
    });
    li.querySelector('[data-approve]').addEventListener('click', function () {
      var old = document.getElementById('delete-item-dialog');
      if (old) old.remove();
      deleteDialog({ kind: li.dataset.kind, n: n, title: li.querySelector('a').textContent, author: name }).showModal();
    });
  });

  var want = { delete: 'delete-item-dialog', request: 'request-deletion-dialog', decline: 'decline-deletion-dialog' }[q.get('dialog')];
  var ready = want && document.getElementById(want);
  if (ready) ready.showModal();
})();
