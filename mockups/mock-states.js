(function () {
  var AUTHOR = ['Author', ['Local account', ''], ['Outside author', 'author=outside'], ['Offered to you', 'author=offered'], ['Claimed by you', 'author=claimed']];
  var status = function (label, state) { return [label, 'id=1&state=' + state]; };
  var FINDING = ['Find symbol', ['Closed', ''], ['Empty', 'symbols=find'], ['Part of a name', 'symbols=find-results'], ['Starts of words', 'symbols=find-words'], ['Still reading', 'symbols=find-reading'], ['Too large', 'symbols=find-large'], ['Server busy', 'symbols=find-busy'], ['Nothing found', 'symbols=find-none'], ['Limit reached', 'symbols=find-limited'], ['Error', 'symbols=find-error']];
  var SYMBOLS = [['Symbol box', ['Closed', ''], ['Results', 'symbols=results'], ['Several definitions', 'symbols=several'], ['On the definition', 'symbols=definition'], ['Looking up', 'symbols=loading'], ['Still reading', 'symbols=reading'], ['Too large', 'symbols=large'], ['Server busy', 'symbols=busy'], ['Your other commits', 'symbols=own-busy'], ['Nothing found', 'symbols=none'], ['Error', 'symbols=error'], ['Limit reached', 'symbols=limited']], FINDING];
  var LONG = 'path=internal/service/code_service.go&outline=';
  var OUTLINE = ['Outline', ['Open', LONG + 'open'], ['Filtered', LONG + 'filter'], ['Markdown', 'state=markdown&outline=open'], ['Loading', LONG + 'loading'], ['Partly read', LONG + 'partly'], ['Cut short', LONG + 'cut'], ['No names', LONG + 'none'], ['Too large', LONG + 'large'], ['Not readable', LONG + 'skipped'], ['Server busy', LONG + 'busy'], ['Error', LONG + 'error'], ['Limit reached', LONG + 'limited']];
  var REFUSED = [['Allowed', ''], ['Not approved', 'may=approved'], ['Signed out', 'may=anon'], ['Banned', 'may=banned']];
  var OPENING = ['Opening one'].concat(REFUSED), COMMENTING = ['Commenting'].concat(REFUSED);
  var ASKING = [['Administrator', ''], ['Administrator, request waiting', 'deletion=waiting'], ['Author', 'deletion=author'], ['Author, asked', 'deletion=asked'], ['Author, declined', 'deletion=declined'], ['Reader', 'deletion=reader']];
  var DELETING = ['Deleting'].concat(ASKING, [['Delete dialog', 'dialog=delete'], ['Request dialog', 'deletion=author&dialog=request'], ['Decline dialog', 'deletion=waiting&dialog=decline']]);
  var SEVERAL = ['Deleting', ['None selected', ''], ['Two selected', 'selected=1'], ['Dialog', 'selected=1&dialog=delete']];
  var PAGES = {
    'pulls.html': [AUTHOR, OPENING, SEVERAL],
    'pull_new.html': [OPENING],
    'issues.html': [AUTHOR, OPENING, SEVERAL],
    'issues_closed.html': [SEVERAL],
    'issue_new.html': [OPENING],
    'discussions.html': [AUTHOR, OPENING],
    'discussion_new.html': [OPENING],
    'issue_detail.html': [AUTHOR, COMMENTING, DELETING],
    'discussion_detail.html': [AUTHOR, COMMENTING, DELETING],
    'pr.html': [AUTHOR, COMMENTING.concat([['Author banned', 'may=author']]), DELETING.concat([['Delete dialog, stacked', 'dialog=delete&pull=stacked'], ['Delete dialog, merged', 'dialog=delete&pull=merged']]), ['Revert, when merged', ['Closed', ''], ['Dialog', 'apply=revert'], ['Conflict', 'apply=conflict'], ['Nothing to do', 'apply=empty']]],
    'deleted.html': [['Viewing as', ['Reader', ''], ['Administrator', 'as=admin'], ['Administrator, it was private', 'as=private']], ['Pull request', ['Reader', 'kind=pull request'], ['Administrator', 'as=admin&kind=pull request']]],
    'blob.html': SYMBOLS.concat([OUTLINE, ['Page width', ['Full window', LONG + 'open&wide=1']]]),
    'blame.html': SYMBOLS,
    'commit.html': SYMBOLS.concat([['Revert and cherry-pick', ['Closed', ''], ['Revert', 'apply=revert'], ['Cherry-pick', 'apply=pick'], ['Merge commit', 'apply=merge'], ['Private commit', 'apply=private'], ['Conflict', 'apply=conflict'], ['Nothing to do', 'apply=empty']]]),
    'compare.html': SYMBOLS,
    'refs.html': [['Private branches, viewing as', ['Creator', ''], ['Administrator', 'as=admin'], ['Invited', 'as=invited']]],
    'login.html': [['Passkeys', ['Offered', ''], ['Refused', 'passkey=failed'], ['LDAP account', 'passkey=sso'], ['Wrong address', 'passkey=host']]],
    'totp_verify.html': [['Account', ['No passkey', ''], ['Has a passkey', 'passkey=1'], ['Has a passkey, locked', 'passkey=1&locked=1']]],
    'account_settings.html': [['Passkeys', ['Two', ''], ['None', 'passkeys=none'], ['Prompt closed', 'passkeys=continue'], ['Limit reached', 'passkeys=full'], ['Hostname changed', 'passkeys=moved'], ['LDAP account', 'passkeys=ldap'], ['Wrong address', 'passkeys=host'], ['Unavailable', 'passkeys=off']]],
    'admin_settings.html': [['Passkeys', ['Working', ''], ['Unusable base_url', 'passkeys=http'], ['Hostname changed', 'passkeys=moved']]],
    'sso_settings.html': [
      ['SCIM', ['SAML never set up', ''], ['Off', 'scim=off'], ['On, no request yet', 'scim=new'], ['Token just created', 'scim=token'], ['On, with conflicts', 'scim=on'], ['On, SAML turned off', 'scim=warn']],
      ['Link', ['Verified', 'link=verified'], ['Unverified', 'link=unverified'], ['Superadmin', 'link=superadmin'], ['Two at once', 'link=verified,unverified']],
      ['Groups', ['Off', 'scim=on&groups=off'], ['From SAML', 'groups=saml'], ['From SCIM', 'scim=on&groups=scim']]
    ],
    'admin_user.html': [['Single sign-on', ['Local account', ''], ['Provisioned', 'u=rchen'], ['Suspended by SCIM', 'u=lena']]],
    'repo_import.html': [
      ['Form', ['Empty', ''], ['GitHub token', 'more=1&source=github'], ['GitLab token', 'more=1&source=gitlab'], ['Other host', 'more=1'], ['Kept in sync', 'sync=1']],
      ['Status', status('Queued', 'queued'), status('Copying code', 'copying'), status('Running', 'running'), status('Rate limited', 'waiting'), status('Paused: token', 'paused'),
        status('Paused: private source', 'private'), status('Cancelled', 'cancelled'), status('Done', 'done'), status('Done, some missing', 'report'), status('Failed', 'failed')],
      ['Code only', ['Plays through', 'id=1'], status('Done, LFS warning', 'warning')]
    ],
    'my_repositories.html': [['Imports', ['None', ''], ['Running', 'imports=running'], ['Finished, not opened yet', 'imports=ended'], ['Several', 'imports=mixed']]],
    'repo.html': [['Import banner', ['None', ''], ['Running', 'import=running'], ['Paused', 'import=paused'], ['Running, as a reader', 'import=reader'], ['Finished', 'import=done']], FINDING],
    'tree.html': [FINDING]
  };
  var page = location.pathname.split('/').pop().replace(/\.html$/, '') + '.html', here = location.search.replace(/^\?/, '');
  var bar = document.createElement('div');
  bar.setAttribute('aria-label', 'Mock state');
  bar.className = 'flex flex-col gap-3 text-[12px] text-muted-foreground';
  (PAGES[page] || [AUTHOR]).forEach(function (group) {
    var row = document.createElement('div');
    row.setAttribute('role', 'group');
    row.setAttribute('aria-label', group[0]);
    row.className = 'flex flex-wrap items-center gap-2';
    row.innerHTML = '<span class="w-full font-medium text-foreground">' + group[0] + '</span>';
    group.slice(1).forEach(function (state) {
      var b = document.createElement('button');
      b.type = 'button';
      b.textContent = state[0];
      b.className = 'h-7 px-2.5 rounded-md border border-input hover:bg-accent aria-pressed:border-foreground/40 aria-pressed:bg-accent aria-pressed:text-foreground';
      b.setAttribute('aria-pressed', String(state[1] === here));
      b.addEventListener('click', function () { if (state[1] !== here) location.href = page + (state[1] ? '?' + state[1] : '') + location.hash; });
      row.appendChild(b);
    });
    bar.appendChild(row);
  });
  document.currentScript.after(bar);
})();
