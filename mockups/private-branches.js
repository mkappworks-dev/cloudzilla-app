// Private branches: the badge, the lock of a list row, the Invite list and its dialogs, shared by refs.html, pr.html
// and the lists. czPrivate.viewer is creator, admin or invited; only the first two manage a list. ?archived=1 is an
// archived repository, where only an administrator still removes people.
(function () {
  var LOCK = '<rect x="5" y="11" width="14" height="10" rx="2"></rect><path d="M8 11V7a4 4 0 018 0v4"></path>';
  function lock(size, width) {
    return '<svg class="shrink-0" width="' + size + '" height="' + size + '" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="' + width + '" aria-hidden="true" focusable="false">' + LOCK + '</svg>';
  }
  var BTN = 'inline-flex items-center justify-center gap-1.5 rounded-md font-medium transition-colors ';
  var OUTLINE = BTN + 'border border-input bg-card hover:bg-accent hover:text-accent-foreground ';
  var DIALOG = 'rounded-lg border border-border bg-popover text-popover-foreground p-0 w-[520px] max-w-[calc(100vw-2rem)] max-h-[calc(100dvh-2rem)] overflow-y-auto mt-[12vh] mb-auto backdrop:bg-scrim backdrop:backdrop-blur-xs';

  var LISTS = {
    7: {
      creator: 'daisy',
      branches: [{ name: 'fix/login-hole', pull: 361 }, { name: 'fix/login-hole-tests', pull: 362 }],
      people: [{ name: 'yumi', by: 'daisy' }, { name: 'aki', by: 'daisy', work: true }, { name: 'rchen', by: 'malith', asleep: true }],
      others: [365, 368]
    },
    9: { creator: 'mkappworks', branches: [{ name: 'spike/billing-export' }], people: [] }
  };

  function esc(s) { var d = document.createElement('div'); d.textContent = s; return d.innerHTML; }
  function avatar(name) {
    return '<span class="inline-grid place-items-center shrink-0 rounded-full bg-muted border border-border font-medium text-muted-foreground h-7 w-7 text-xs" aria-hidden="true">' + esc(name.slice(0, 1).toUpperCase()) + '</span>';
  }
  function count(id) { return LISTS[id].people.filter(function (p) { return !p.asleep; }).length + 1; }
  function people(n) { return n + (n === 1 ? ' person' : ' people'); }

  var api = window.czPrivate = {
    lists: LISTS,
    viewer: new URLSearchParams(location.search).get('as') || 'creator',
    badge: '<span class="inline-flex shrink-0 items-center gap-1.5 h-[22px] px-2 rounded-full border text-xs font-medium border-foreground/25 text-foreground">' + lock(11, 2) + 'Private</span>',
    icon: '<span class="inline-flex text-muted-foreground" title="Private" role="img" aria-label="Private">' + lock(13, 1.75) + '</span>',
    lock: lock,
    count: count,
    people: people,
    archived: new URLSearchParams(location.search).get('archived') === '1',
    manages: function () { return api.viewer !== 'invited'; },
    changes: function () { return api.manages() && !api.archived; },
    removes: function (p) { return api.viewer === 'admin' || api.changes() && !p.work; },
    note: function (p) {
      if (p.asleep) return 'No access to this repository. The invite works again if they get it back.';
      return 'Invited by ' + esc(p.by) + (api.changes() && !api.removes(p) ? ' · has a pull request or branch here, so only an administrator can remove them' : '');
    },
    openButton: function (id) {
      return '<button type="button" data-invite-list="' + id + '" class="shrink-0 rounded-sm text-xs text-muted-foreground underline underline-offset-2 decoration-muted-foreground/50 hover:text-foreground focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring">' + people(count(id)) + '</button>';
    },
    branchList: function (id) {
      return '<ul class="flex flex-col gap-1.5">' + LISTS[id].branches.map(function (b) {
        return '<li class="flex min-w-0 items-center gap-2 text-[13px] text-foreground"><a href="tree.html" class="min-w-0 truncate font-mono hover:underline">' + esc(b.name) + '</a>' +
          (b.pull ? '<a href="pr.html#vis=private" class="shrink-0 text-xs text-muted-foreground hover:text-foreground hover:underline">#' + b.pull + '</a>' : '') + '</li>';
      }).join('') + (LISTS[id].others ? '<li class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-[13px] text-foreground"><span>Other open pull requests</span>' +
        LISTS[id].others.map(function (n) { return '<a href="pr.html#vis=private" class="shrink-0 text-xs text-muted-foreground hover:text-foreground hover:underline">#' + n + '</a>'; }).join('') + '</li>' : '') + '</ul>';
    },
    reveal: function (id) {
      var l = LISTS[id], n = l.branches.filter(function (b) { return b.pull; }).length + (l.others || []).length;
      return (l.branches.length > 1 ? 'these branches with their commits and Runs' : 'the branch with its commits and Runs') +
        (n === 0 ? '' : n === 1 ? ', and one open pull request with its whole conversation' : ', and ' + n + ' open pull requests with their whole conversations');
    },
    inviteForm: function (id) {
      if (api.archived) return '<p class="rounded-md border border-border bg-muted px-3 py-2.5 text-[13px] leading-snug text-muted-foreground">This repository is archived, so nobody can be invited and nothing can be made visible.' + (api.viewer === 'admin' ? ' You can still remove people.' : '') + '</p>';
      if (!api.manages()) return '';
      return '<form data-invite="' + id + '" class="flex items-end gap-2"><div class="min-w-0 flex-1"><label for="invite-name-' + id + '" class="mb-1.5 block text-[12px] font-medium text-muted-foreground">Invite someone</label>' +
        '<input id="invite-name-' + id + '" data-suggest="/search/people" name="name" required autocomplete="off" spellcheck="false" placeholder="Username" aria-describedby="invite-hint-' + id + '" class="flex h-9 w-full rounded-md border border-input bg-field px-3 py-1 text-sm shadow-xs placeholder:text-muted-foreground" /></div>' +
        '<button type="submit" class="' + BTN + 'bg-primary text-primary-foreground hover:bg-primary/90 h-9 px-4 text-sm">Invite</button></form>' +
        '<p id="invite-hint-' + id + '" class="mt-1.5 text-xs text-muted-foreground">They must be able to read this repository. An invite lets them see ' + (LISTS[id].others ? 'everything above' : LISTS[id].branches.length > 1 ? 'every branch above' : 'the branch') + '; pushing still needs write access.</p>';
    },
    peopleList: function (id) {
      var l = LISTS[id];
      function row(name, note, asleep, remove) {
        return '<li class="flex items-center gap-3 px-3 py-2.5">' + avatar(name) + '<div class="min-w-0 flex-1"><p class="truncate text-sm font-medium">' + esc(name) + '</p><p class="text-xs text-muted-foreground">' + note + '</p></div>' +
          (remove ? '<button type="button" data-uninvite="' + esc(name) + '" data-list="' + id + '" class="' + OUTLINE + 'h-8 px-3 text-[13px]" aria-label="Remove ' + esc(name) + '">Remove</button>' : '') + '</li>';
      }
      return '<ul class="divide-y divide-border rounded-md border border-border bg-card" aria-label="People who can see it">' +
        row(l.creator, 'Creator · manages this list', false, false) +
        l.people.map(function (p) {
          return row(p.name, api.note(p), p.asleep, api.removes(p));
        }).join('') +
        '<li class="px-3 py-2.5 text-xs text-muted-foreground">Repository administrators can always see private branches.</li></ul>';
    },
    open: function (id) {
      var l = LISTS[id], many = l.branches.length > 1, d = dialog('private-list-dialog');
      d.innerHTML = '<div class="sticky top-0 z-10 flex flex-col gap-1 border-b border-border bg-popover p-5"><h2 id="private-list-dialog-title" class="flex min-w-0 items-center gap-2 text-base font-semibold leading-tight">' + lock(14, 2) + '<span class="min-w-0 wrap-anywhere">Who can see ' + (many ? 'these branches' : esc(l.branches[0].name)) + '</span></h2>' +
        '<p class="text-[13px] leading-snug text-muted-foreground">' + (many ? 'They build on each other, so they share one list.' : 'Branches built on it join this list.') + '</p></div>' +
        '<div class="flex flex-col gap-5 p-5 text-sm">' + (many || l.others ? '<div>' + api.branchList(id) + '</div>' : '') + (api.manages() || api.archived ? '<div>' + api.inviteForm(id) + '</div>' : '') + api.peopleList(id) +
        (api.viewer === 'admin' ? '<p class="text-xs text-muted-foreground">The audit log calls this list ' + id + ', without branch names.</p>' : '') + '</div>' +
        '<div class="sticky bottom-0 z-10 flex items-center justify-between gap-2 border-t border-border bg-popover p-5">' +
        (api.changes() ? '<button type="button" data-make-visible="' + id + '" class="' + OUTLINE + 'h-9 px-4 text-sm">Make visible</button>' : '<span></span>') +
        '<button type="button" data-close-dialog class="' + BTN + 'bg-primary text-primary-foreground hover:bg-primary/90 h-9 px-4 text-sm">Done</button></div>';
      if (!d.open) d.showModal();
    },
    confirm: function (o) {
      var d = dialog('private-confirm-dialog');
      d.innerHTML = '<form><div class="flex flex-col gap-1 border-b border-border p-5"><h2 id="private-confirm-dialog-title" class="text-base font-semibold leading-tight wrap-anywhere">' + o.title + '</h2></div>' +
        '<div class="flex flex-col gap-3 p-5 text-[13px] leading-relaxed text-muted-foreground">' + o.body + '</div>' +
        '<div class="flex items-center justify-end gap-2 border-t border-border p-5"><button type="button" data-close-dialog class="' + OUTLINE + 'h-9 px-4 text-sm">Cancel</button><button type="submit" class="' + BTN + 'bg-primary text-primary-foreground hover:bg-primary/90 h-9 px-4 text-sm">' + o.ok + '</button></div></form>';
      d.querySelector('form').addEventListener('submit', function (e) { e.preventDefault(); d.close(); (o.done || function () {})(); });
      d.showModal();
    },
    makePrivate: function (name, above) {
      api.confirm({
        title: 'Make ' + esc(name) + ' private?', ok: 'Make private',
        body: '<p>Only you, the people you invite and repository administrators will see it, with its pull requests and Runs.</p>' +
          (above ? '<p>These branches build on it, so they become private too:</p><ul class="flex flex-col gap-1 text-foreground">' + above.map(function (b) { return '<li class="font-mono">' + esc(b) + '</li>'; }).join('') + '</ul>' : '') +
          '<p>Anyone who already fetched it keeps their copy, and so does a push mirror.</p>',
        done: function () { czToast(name + ' is private.'); }
      });
    }
  };

  function dialog(id) {
    var d = document.getElementById(id);
    if (d) return d;
    d = document.createElement('dialog');
    d.id = id;
    d.className = DIALOG;
    d.setAttribute('aria-labelledby', id + '-title');
    document.body.appendChild(d);
    return d;
  }

  document.addEventListener('click', function (e) {
    var b = e.target.closest('[data-invite-list], [data-close-dialog], [data-uninvite], [data-make-visible]');
    if (!b) return;
    if (b.dataset.inviteList) api.open(b.dataset.inviteList);
    else if (b.hasAttribute('data-close-dialog')) b.closest('dialog').close();
    else if (b.dataset.uninvite) {
      var l = LISTS[b.dataset.list];
      l.people = l.people.filter(function (p) { return p.name !== b.dataset.uninvite; });
      changed(b.dataset.list);
      czToast(b.dataset.uninvite + ' can no longer see it.');
    } else {
      var id = b.dataset.makeVisible;
      api.confirm({
        title: 'Make ' + (LISTS[id].branches.length > 1 ? 'these branches' : LISTS[id].branches[0].name) + ' visible?', ok: 'Make visible',
        body: '<p>Everyone who can read this repository will see ' + api.reveal(id) + '. This can\'t be undone for people who fetch them.</p>' + api.branchList(id) + '<p>Merged and closed pull requests stay private until you reveal each one.</p>',
        done: function () { document.querySelectorAll('dialog[open]').forEach(function (d) { d.close(); }); czToast('Visible to everyone who can read the repository.'); }
      });
    }
  });
  document.addEventListener('submit', function (e) {
    var id = e.target.dataset && e.target.dataset.invite;
    if (!id) return;
    e.preventDefault();
    var name = e.target.elements.name.value.trim();
    if (!name) return;
    LISTS[id].people.push({ name: name, by: 'you' });
    changed(id);
    czToast('Invited ' + name + '.');
  });
  function changed(id) {
    var d = document.getElementById('private-list-dialog');
    if (d && d.open) api.open(id);
    document.dispatchEvent(new CustomEvent('private:changed'));
  }
})();
