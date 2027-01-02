/* App shell for the mockups, mirroring internal/view/layout/layout.templ.
 *
 *   <div id="cz-header" data-repo-tab="issues"></div>      repo pages (code pull_requests issues milestones actions
 *                                                          discussions projects wiki releases settings)
 *   <div id="cz-header" data-account-tab="repositories">   signed-in account pages (overview repositories gists
 *                                                          pulls issues attention activity settings)
 *   <div id="cz-header"></div>                             no subnav
 *   <div id="cz-header" data-anon></div>                   signed-out header
 *   data-owner="acme-corp" data-repo="x"                   workspace and repo shown in the switchers; the signed-in
 *                                                          user stays mkappworks
 *   data-admin-mode (or ?admin_mode=1 in the URL)          the "Acting as instance admin" banner under the header
 *   <div id="cz-footer"></div>                             optional; renders the layout footer
 *   ?outsider=ada in the URL                               a page of an owner the signed-in user has no role with
 *   ?nojs=1 in the URL                                     the page as it renders without scripts: .js-only controls
 *                                                          hide and the <noscript> stand-ins show
 *
 * The markup is a fixed template. The owner can come from the URL, so it is stripped to name characters. */
(function () {
  // An instance serves no docs of its own, so layout.templ links to the upstream repo; so do the mocks.
  var REPO_URL = 'https://github.com/mkappworks-dev/cloudzilla-app/';
  var DOCS_URL = REPO_URL + 'tree/main/docs';
  var API_URL = REPO_URL + 'blob/main/docs/api-reference.md';
  var CHANGELOG_URL = REPO_URL + 'blob/main/CHANGELOG.md';

  var ICON = {
    code: '<polyline points="16 18 22 12 16 6"/><polyline points="8 6 2 12 8 18"/>',
    pull_requests: '<circle cx="6" cy="6" r="2"/><circle cx="6" cy="18" r="2"/><circle cx="18" cy="18" r="2"/><path d="M6 8v8M6 18h6a6 6 0 006-6v-2"/>',
    issues: '<circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="3"/>',
    milestones: '<path d="M4 15s1-1 4-1 5 2 8 2 4-1 4-1V3s-1 1-4 1-5-2-8-2-4 1-4 1z"/><line x1="4" y1="22" x2="4" y2="15"/>',
    actions: '<circle cx="12" cy="12" r="9"/><polygon points="10 8 16 12 10 16 10 8"/>',
    discussions: '<path d="M21 11.5a8.38 8.38 0 01-.9 3.8 8.5 8.5 0 01-7.6 4.7 8.38 8.38 0 01-3.8-.9L3 21l1.9-5.7a8.38 8.38 0 01-.9-3.8 8.5 8.5 0 014.7-7.6 8.38 8.38 0 013.8-.9h.5a8.48 8.48 0 018 8v.5z"/>',
    projects: '<rect x="3" y="3" width="7" height="9" rx="1"/><rect x="14" y="3" width="7" height="5" rx="1"/><rect x="14" y="12" width="7" height="9" rx="1"/><rect x="3" y="16" width="7" height="5" rx="1"/>',
    wiki: '<path d="M4 19.5A2.5 2.5 0 016.5 17H20"/><path d="M6.5 2H20v20H6.5A2.5 2.5 0 014 19.5v-15A2.5 2.5 0 016.5 2z"/>',
    insights: '<line x1="18" y1="20" x2="18" y2="10"/><line x1="12" y1="20" x2="12" y2="4"/><line x1="6" y1="20" x2="6" y2="14"/>',
    security: '<path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/>',
    releases: '<path d="M20.59 13.41l-7.17 7.17a2 2 0 01-2.83 0L2 12V2h10l8.59 8.59a2 2 0 010 2.82z"/><line x1="7" y1="7" x2="7.01" y2="7"/>',
    packages: '<path d="M21 16V8a2 2 0 00-1-1.73l-7-4a2 2 0 00-2 0l-7 4A2 2 0 003 8v8a2 2 0 001 1.73l7 4a2 2 0 002 0l7-4A2 2 0 0021 16z"/><polyline points="3.27 6.96 12 12.01 20.73 6.96"/><line x1="12" y1="22.08" x2="12" y2="12"/>',
    settings: '<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 00.33 1.82l.06.06a2 2 0 01-2.83 2.83l-.06-.06a1.65 1.65 0 00-1.82-.33 1.65 1.65 0 00-1 1.51V21a2 2 0 01-4 0v-.09A1.65 1.65 0 009 19.4a1.65 1.65 0 00-1.82.33l-.06.06a2 2 0 01-2.83-2.83l.06-.06a1.65 1.65 0 00.33-1.82 1.65 1.65 0 00-1.51-1H3a2 2 0 010-4h.09A1.65 1.65 0 004.6 9a1.65 1.65 0 00-.33-1.82l-.06-.06a2 2 0 012.83-2.83l.06.06a1.65 1.65 0 001.82.33H9a1.65 1.65 0 001-1.51V3a2 2 0 014 0v.09a1.65 1.65 0 001 1.51 1.65 1.65 0 001.82-.33l.06-.06a2 2 0 012.83 2.83l-.06.06a1.65 1.65 0 00-.33 1.82V9a1.65 1.65 0 001.51 1H21a2 2 0 010 4h-.09a1.65 1.65 0 00-1.51 1z"/>',
    user: '<path d="M20 21v-2a4 4 0 00-4-4H8a4 4 0 00-4 4v2"/><circle cx="12" cy="7" r="4"/>',
    star: '<polygon points="12 2 15.09 8.26 22 9.27 17 14.14 18.18 21.02 12 17.77 5.82 21.02 7 14.14 2 9.27 8.91 8.26 12 2"/>',
    lock: '<rect x="3" y="11" width="18" height="11" rx="2"/><path d="M7 11V7a5 5 0 0110 0v4"/>',
    shield: '<path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/>',
    book: '<path d="M2 3h6a4 4 0 014 4v14a3 3 0 00-3-3H2z"/>',
    clock: '<circle cx="12" cy="12" r="10"/><path d="M12 6v6l4 2"/>',
    logout: '<path d="M9 21H5a2 2 0 01-2-2V5a2 2 0 012-2h4"/><polyline points="16 17 21 12 16 7"/><line x1="21" y1="12" x2="9" y2="12"/>',
    plus: '<path d="M12 5v14M5 12h14"/>',
    file: '<path d="M14 2H6a2 2 0 00-2 2v16a2 2 0 002 2h12a2 2 0 002-2V8z"/><polyline points="14 2 14 8 20 8"/>',
    repo: '<path d="M2 3h6a4 4 0 014 4v14a3 3 0 00-3-3H2z"/><path d="M22 3h-6a4 4 0 00-4 4v14a3 3 0 013-3h7z"/>',
    import: '<path d="M21 15v4a2 2 0 01-2 2H5a2 2 0 01-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" y1="15" x2="12" y2="3"/>',
    org: '<path d="M3 21h18M3 7h18M5 21V7l7-4 7 4v14"/>',
    compass: '<circle cx="12" cy="12" r="10"/><polygon points="16.24 7.76 14.12 14.12 7.76 16.24 9.88 9.88 16.24 7.76"/>',
  };

  function svg(name, size, extra) {
    return '<svg width="' + size + '" height="' + size + '" viewBox="0 0 24 24" fill="none" stroke="currentColor" ' +
      'stroke-width="1.75" aria-hidden="true" focusable="false"' + (extra || '') + '>' + ICON[name] + '</svg>';
  }

  var SEP = '<svg class="text-muted-foreground" width="14" height="14" viewBox="0 0 24 24" fill="none" ' +
    'stroke="currentColor" stroke-width="1" aria-hidden="true" focusable="false"><path d="M16 4L8 20"/></svg>';
  var CHEVRON = '<svg class="text-muted-foreground" width="12" height="12" viewBox="0 0 24 24" fill="none" ' +
    'stroke="currentColor" stroke-width="1.5" aria-hidden="true" focusable="false"><path d="M7 10l5 5 5-5"/></svg>';

  var ITEM = 'flex items-center gap-2 px-2 py-1.5 rounded-xs hover:bg-accent hover:text-accent-foreground ' +
    'focus:bg-accent focus:text-accent-foreground focus:outline-hidden whitespace-nowrap';
  var PANEL = 'hidden absolute top-full mt-1.5 z-50 min-w-[12rem] rounded-md border border-border bg-popover ' +
    'text-popover-foreground shadow-md p-1 text-sm';

  // Shape tells the two kinds of owner apart: people are round, organizations square.
  function chip(name) {
    return '<span class="relative inline-grid place-items-center h-5 w-5 shrink-0 overflow-hidden ' + (ORGS[name] || MEMBER_ORGS.indexOf(name) >= 0 ? 'rounded-sm ' : 'rounded-full ') +
      'bg-accent border border-border text-xs font-medium" aria-hidden="true">' + name.charAt(0).toUpperCase() + '</span>';
  }
  function label(text) {
    return '<div class="px-2 py-1.5 text-xs uppercase tracking-wider text-muted-foreground">' + text + '</div>';
  }
  var DIVIDER = '<div role="separator" class="my-1 h-px bg-border"></div>';
  function link(href, inner, cls) {
    var ext = /^https?:/.test(href) ? ' target="_blank" rel="noopener"' : '';
    return '<a href="' + href + '"' + ext + ' role="menuitem" class="' + ITEM + (cls ? ' ' + cls : '') + '">' + inner + '</a>';
  }
  function menu(trigger, triggerCls, aria, align, body, title) {
    return '<div class="relative inline-block" data-shell-menu>' +
      '<button type="button" class="' + triggerCls + '" aria-haspopup="menu" aria-expanded="false"' +
      (aria ? ' aria-label="' + aria + '"' : '') + (title ? ' title="' + title + '"' : '') + '>' + trigger + '</button>' +
      '<div role="menu" class="' + PANEL + ' ' + (align === 'end' ? 'right-0' : 'left-0') + '">' + body + '</div></div>';
  }

  var mount = document.getElementById('cz-header');
  var ds = mount ? mount.dataset : {};
  var anon = mount && (mount.hasAttribute('data-anon') || /[?&]may=anon(&|$)/.test(location.search));
  // The app's <noscript> stand-ins are inert when a script inserts them, so ?nojs=1 shows them as plain markup.
  var nojs = /[?&]nojs=1(&|$)/.test(location.search);
  if (nojs) document.head.insertAdjacentHTML('beforeend', '<style>.js-only { display: none !important; }</style>');
  function noscript(html) { return nojs ? html : '<noscript>' + html + '</noscript>'; }
  var adminMode = !anon && ((mount && mount.hasAttribute('data-admin-mode')) || /[?&]admin_mode=1(&|$)/.test(location.search));
  var repoTab = ds.repoTab || '';
  // ?may= draws the page for someone who can't write and whom the Contributions settings refuse.
  var may = new URLSearchParams(location.search).get('may');
  var refused = may === 'approved' || may === 'banned';
  // As attachmentsURL in layout.templ: editors on repository pages take images, the wiki's do not.
  if (repoTab && repoTab !== 'wiki' && !anon) document.body.setAttribute('data-attachments-url', '');
  var accountTab = ds.accountTab || '';
  var exploreTab = ds.exploreTab || '';
  var orgTab = ds.orgTab || '';
  var me = 'mkappworks';
  var owner = (new URLSearchParams(location.search).get('outsider') || ds.owner || me).replace(/[^\w-]/g, '');
  var repo = ds.repo || 'cloudzilla';
  var ORGS = { 'acme-corp': 1, 'stitch-labs': 1 };
  var MEMBER_ORGS = ['acme-corp', 'stitch-labs', 'northwind', 'globex', 'initech', 'umbrella-labs', 'hooli', 'pied-piper', 'wayne-ent'];
  var viewing = owner !== me && MEMBER_ORGS.indexOf(owner) < 0;
  var ownerPage = ORGS[owner] ? 'org_profile.html' : viewing ? 'profile.html?state=other' : 'profile.html';

  // Mirrors switcherLimit in layout.templ: past it the list gets a filter field and the rest render hidden.
  var SWITCHER_LIMIT = 8;
  function switcher(noun, placeholder, rows, allHref, allLabel, carryQuery) {
    var filter = rows.length > SWITCHER_LIMIT;
    var html = filter
      ? '<div class="p-1 pb-1.5"><input type="text" data-switcher-filter placeholder="' + placeholder + '" aria-label="' +
        placeholder.replace('…', '') + '" autocomplete="off" spellcheck="false" class="h-7 w-full rounded-md border ' +
        'border-input bg-field px-2 text-[13px] placeholder:text-muted-foreground focus:outline-hidden ' +
        'focus:ring-1 focus:ring-ring" /></div>'
      : '';
    html += rows.map(function (r, i) {
      return '<a href="' + r[0] + '" role="menuitem" data-switcher-item data-name="' + r[2] + '" class="' + ITEM +
        (i >= SWITCHER_LIMIT ? ' hidden' : '') + '">' + r[1] + '</a>';
    }).join('');
    html += '<div data-switcher-empty class="hidden px-2 py-1.5 text-muted-foreground">No ' + noun + ' match</div>';
    var label = rows.length > SWITCHER_LIMIT ? 'View all ' + rows.length + ' ' + noun : allLabel;
    return html + DIVIDER + '<a href="' + allHref + '" role="menuitem" data-switcher-all data-label="' + label + '"' +
      (carryQuery ? ' data-base="' + allHref + '"' : '') + ' class="' + ITEM + '">' + label + '</a>';
  }

  var workspaceBlock = '';
  if (!anon) {
    workspaceBlock = '<div class="' + (repoTab ? 'hidden sm:contents' : 'contents') + '">' + SEP + menu(
      chip(owner) + '<span class="sr-only">Switch account or organization, current: </span><span class="font-medium whitespace-nowrap truncate max-w-28 lg:max-w-64">' + owner + '</span>' + CHEVRON,
      'flex items-center gap-2 -ml-1 px-2 h-7 min-w-0 rounded-md hover:bg-accent text-sm font-medium',
      '', 'start',
      (viewing ? link(ownerPage, chip(owner) + '<span class="flex-1 truncate max-w-64">' + owner +
        '</span><span class="text-xs text-muted-foreground">Viewing</span>') + DIVIDER : '') +
      label('Account / orgs') +
      switcher('organizations', 'Find an organization…', [[me, 'Personal', 'home.html']].concat(
        MEMBER_ORGS.map(function (o, i) { return [o, i === 1 ? 'Owner' : 'Member', 'org_profile.html']; })
      ).map(function (o) {
        return [o[2], chip(o[0]) + '<span class="flex-1 truncate max-w-64">' + o[0] + '</span>' +
          '<span class="text-xs text-muted-foreground">' + o[1] + '</span>', o[0]];
      }), 'organizations.html', 'Your organizations', false).replace(DIVIDER,
        DIVIDER + link('new_organization.html', svg('plus', 13, ' class="text-muted-foreground"').replace('stroke-width="1.75"', 'stroke-width="2"') + 'New organization'))
    ) + '</div>';
  }
  var repoBlock = '';
  if (!anon && repoTab) {
    repoBlock = SEP + menu(
      '<span class="font-medium truncate max-w-28 sm:max-w-64">' + repo + '</span>' +
      '<svg class="text-muted-foreground" width="10" height="10" viewBox="0 0 24 24" fill="none" stroke="currentColor" ' +
      'stroke-width="2" aria-hidden="true" focusable="false"><path d="M6 9l6 6 6-6"/></svg>',
      'flex items-center gap-2 -ml-1 px-2 h-7 min-w-0 rounded-md hover:bg-accent text-sm',
      'Switch repository, current: ' + owner + '/' + repo, 'start',
      label(owner + ' repositories') +
      switcher('repositories', 'Find a repository…', ['cloudzilla', 'benchlabs-site', 'go-service-starter', 'cloudzilla-runner',
        'cloudzilla-docs', 'dotfiles', 'storage-bench', 'go-git-fork', 'ldap-test', 'infra', 'website', 'cz-cli']
        .map(function (r) { return ['repo.html', '<span class="truncate max-w-64">' + r + '</span>', r]; }),
        ownerPage + (viewing ? '&' : '?') + 'tab=repositories', 'All repositories', true)) +
      '<span class="hidden sm:inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-full border font-medium h-[22px] px-2 text-xs ' +
      // Mock only: ?repo=private shows the header of a private repository.
      (new URLSearchParams(location.search).get('repo') === 'private'
        ? 'border-foreground/25 text-foreground"><svg class="shrink-0" width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><rect x="5" y="11" width="14" height="10" rx="2"></rect><path d="M8 11V7a4 4 0 018 0v4"></path></svg>Private</span>'
        : 'border-foreground/25 text-foreground">Public</span>');
  }

  var apple = /Mac|iPhone|iPad/.test(navigator.platform);
  var search =
    '<button type="button" data-palette-open aria-keyshortcuts="' + (apple ? 'Meta+K' : 'Control+K') + ' /" ' +
    'class="js-only hidden md:flex items-center gap-2 w-48 lg:w-72 h-7 pl-2 pr-1 text-[13px] bg-muted border border-transparent hover:border-input rounded-md text-muted-foreground">' +
    '<svg class="shrink-0" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><circle cx="11" cy="11" r="7"/><path d="M21 21l-4.3-4.3"/></svg>' +
    '<span class="flex-1 text-left truncate">Search or jump to…</span>' +
    '<span class="flex items-center gap-0.5" aria-hidden="true">' +
    '<kbd class="h-5 min-w-5 px-1 grid place-items-center text-xs font-sans leading-none border border-border rounded">' + (apple ? '⌘' : 'Ctrl') + '</kbd>' +
    '<kbd class="h-5 min-w-5 px-1 grid place-items-center text-xs font-sans leading-none border border-border rounded">K</kbd></span></button>';

  // Below md the field above is hidden, so phones get this icon instead; both open the same palette.
  var searchIcon =
    '<button type="button" data-palette-open aria-label="Search or jump to" aria-keyshortcuts="' + (apple ? 'Meta+K' : 'Control+K') + ' /" ' +
    'class="js-only md:hidden h-7 w-7 grid place-items-center rounded-md text-muted-foreground hover:text-foreground hover:bg-accent">' +
    '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><circle cx="11" cy="11" r="7"/><path d="M21 21l-4.3-4.3"/></svg></button>' +
    // Without scripts the palette can't open, so both openers give way to a link to the search page.
    noscript('<a href="search.html" class="h-7 px-1.5 sm:px-2.5 shrink-0 inline-flex items-center gap-1.5 rounded-md text-[13px] text-muted-foreground hover:text-foreground hover:bg-accent">' +
    '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><circle cx="11" cy="11" r="7"/><path d="M21 21l-4.3-4.3"/></svg><span class="max-sm:sr-only">Search</span></a>');

  var bell = '<a href="notifications.html" class="relative h-7 w-7 grid place-items-center text-muted-foreground ' +
    'hover:text-foreground rounded-md hover:bg-accent" aria-label="Notifications, 8 unread">' +
    '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" aria-hidden="true" focusable="false">' +
    '<path d="M6 8a6 6 0 0112 0c0 7 3 9 3 9H3s3-2 3-9"/><path d="M10.3 21a1.94 1.94 0 003.4 0"/></svg>' +
    '<span class="absolute -top-1 -right-1 min-w-[14px] h-[14px] px-1 grid place-items-center bg-destructive-fill ' +
    'text-destructive-fill-foreground text-xs font-medium rounded-full leading-none ring-2 ring-background">8</span></a>';

  var CREATE_GROUPS = [];
  if (!anon && repoTab && !refused) {
    CREATE_GROUPS.push(['This repository', [
      ['issue_new.html', 'New issue', 'issues'], ['pull_new.html', 'New pull request', 'pull_requests'],
      ['discussion_new.html', 'New discussion', 'discussions'], ['new_file.html', 'New file', 'code'],
      ['release_new.html', 'New release', 'releases'], ['milestone_new.html', 'New milestone', 'milestones'],
      ['wiki_new.html', 'New wiki page', 'wiki'],
    ]]);
  } else if (!anon && ORGS[owner]) {
    CREATE_GROUPS.push([owner, [['new_repo.html?owner=' + owner, 'New repository in ' + owner, 'repo']]]);
  }
  if (!anon) {
    CREATE_GROUPS.push(['', [
      ['new_repo.html', 'New repository', 'repo'], ['repo_import.html', 'Import repository', 'import'],
      ['gist_new.html', 'New gist', 'file'], ['new_organization.html', 'New organization', 'org'],
    ]]);
  }
  function createItems() {
    return CREATE_GROUPS.map(function (g, i) {
      return (g[0] ? label(g[0]) : (i ? DIVIDER : '')) + g[1].map(function (it) {
        return link(it[0], svg(it[2], 13, ' class="text-muted-foreground"') + it[1]);
      }).join('');
    }).join('');
  }
  var createMenu = anon ? '' : '<div class="hidden sm:block">' + menu(
    svg('plus', 15).replace('stroke-width="1.75"', 'stroke-width="2"') +
    '<svg width="10" height="10" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><path d="M6 9l6 6 6-6"/></svg>',
    'flex items-center gap-0.5 h-7 px-1.5 rounded-md text-muted-foreground hover:text-foreground hover:bg-accent',
    'Create new…', 'end', createItems(), 'Create new…') + '</div>';

  var themeToggle = '<button type="button" id="theme-toggle" class="js-only text-muted-foreground hover:text-foreground h-7 w-7 ' +
    'grid place-items-center rounded-md border border-input hover:bg-accent" aria-pressed="false" aria-label="Switch to light theme" title="Switch to light theme">' +
    '<svg class="dark-only" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><path d="M21 12.79A9 9 0 1111.21 3 7 7 0 0021 12.79z"/></svg>' +
    '<svg class="light-only hidden" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41"/></svg></button>';

  var userMenu = '<div class="ml-1">' + menu(
    '<span class="inline-grid place-items-center rounded-full bg-muted border border-border font-medium text-muted-foreground h-7 w-7 text-xs" aria-hidden="true">' +
      escHtml(initialsOf(me)) + '</span>',
    'grid rounded-full [&:hover>span]:border-foreground/30',
    'User menu for ' + me, 'end',
    '<div class="px-2.5 py-2"><p class="text-[12px] text-muted-foreground">Signed in as</p>' +
    '<p class="text-[13px] font-medium">' + me + '</p></div>' + DIVIDER +
    link('profile.html', svg('user', 13, ' class="text-muted-foreground"') + 'Your profile') +
    link('profile.html?tab=stars', svg('star', 13, ' class="text-muted-foreground"') + 'Your stars') +
    '<a href="explore.html" role="menuitem" class="lg:hidden ' + ITEM + '">' + svg('compass', 13, ' class="text-muted-foreground"') + 'Explore</a>' +
    // Phones hide the + menu, so its items move here.
    '<div class="sm:hidden">' + DIVIDER + (CREATE_GROUPS.length && !CREATE_GROUPS[0][0] ? label('Create new') : '') + createItems() + '</div>' + DIVIDER +
    link('account_settings.html', svg('settings', 13, ' class="text-muted-foreground"') + 'Settings') +
    (adminMode ? '' : link('admin_mode.html', svg('lock', 13, ' class="text-muted-foreground"') + 'Enter admin mode')) +
    link('admin_settings.html', svg('shield', 13, ' class="text-muted-foreground"') + 'Admin') +
    link(DOCS_URL, svg('book', 13, ' class="text-muted-foreground"') + 'Docs') +
    link(CHANGELOG_URL, svg('clock', 13, ' class="text-muted-foreground"') + 'Changelog') + DIVIDER +
    link('login.html', svg('logout', 13, ' class="text-destructive"') + '<span class="text-destructive">Sign out</span>'), me) + '</div>' +
    noscript('<form method="POST" action="login.html" class="ml-1"><button type="submit" class="h-7 px-2.5 shrink-0 whitespace-nowrap inline-flex items-center gap-1.5 rounded-md border border-input text-[13px] text-foreground hover:bg-accent">' +
    svg('logout', 13, ' class="text-muted-foreground"') + 'Sign out</button></form>');

  var page = location.pathname.replace(/^.*\//, '').replace(/\.html$/, '');
  var anonLinks =
    (page === 'login' ? '' : '<a href="login.html" class="text-sm text-muted-foreground hover:text-foreground px-2.5 h-7 inline-flex items-center">Sign in</a>') +
    (page === 'register' || page === 'signup_complete' ? '' : '<a href="register.html" class="text-sm font-medium h-7 px-3 inline-flex items-center bg-primary text-primary-foreground rounded-md hover:bg-primary/90">Create account</a>');

  function tab(key, text, href, active, extra) {
    var base = 'shrink-0 whitespace-nowrap px-2 py-1.5 rounded-md inline-flex items-center gap-1.5 ' + (extra || '');
    return active
      ? '<a href="' + href + '" aria-current="page" class="' + base + ' bg-accent font-medium text-foreground">' + text + '</a>'
      : '<a href="' + href + '" class="' + base + ' text-muted-foreground hover:text-foreground hover:bg-accent">' + text + '</a>';
  }
  var SUBNAV_CLS = 'max-w-[1400px] mx-auto px-6 py-1.5 flex items-center gap-1 text-sm overflow-x-auto ' +
    '[scrollbar-width:none] [&::-webkit-scrollbar]:hidden';
  function count(n, text) {
    return n ? ' <span class="font-mono text-xs text-muted-foreground ml-0.5" aria-label="' + n + ' ' + text + '">' + n + '</span>' : '';
  }

  var REPO_TABS = [
    ['code', 'Code', 'repo.html', 0], ['pull_requests', 'Pull requests', 'pulls.html', 4],
    ['issues', 'Issues', 'issues.html', 23], ['milestones', 'Milestones', 'milestones.html', 0],
    ['actions', 'Actions', 'actions.html', 0], ['discussions', 'Discussions', 'discussions.html', 5],
    ['projects', 'Projects', 'project.html', 0], ['wiki', 'Wiki', 'wiki.html', 0],
    ['releases', 'Releases', 'releases.html', 3], ['packages', 'Packages', 'repo_packages.html', 4], ['insights', 'Insights', 'pulse.html', 0], ['security', 'Security', 'security_secrets.html', 2],
    ['settings', 'Settings', 'settings.html', 0, 'ml-auto'],
  ];
  var ACCOUNT_TABS = [
    ['overview', 'Overview', 'home.html'], ['repositories', 'Repositories', 'my_repositories.html', 14],
    ['stars', 'Stars', 'stars.html', 6], ['gists', 'Gists', 'gists.html?tab=private', 3],
    ['pulls', 'Pull requests', 'my_pulls.html', 5], ['issues', 'Issues', 'my_issues.html', 7],
    ['attention', 'Attention', 'attention.html', 13], ['activity', 'Activity', 'activity.html'],
    ['organizations', 'Organizations', 'organizations.html'], ['settings', 'Settings', 'account_settings.html', 0, 'ml-auto'],
  ];
  var ORG_TABS = [
    ['overview', 'Overview', 'org_profile.html'], ['repositories', 'Repositories', 'org_profile.html?tab=repositories', 14],
    ['packages', 'Packages', 'org_profile.html?tab=packages', 2], ['people', 'People', 'org_profile.html?tab=people', 47],
    ['teams', 'Teams', 'org_profile.html?tab=teams', 3], ['settings', 'Settings', 'org_settings.html', 0, 'ml-auto'],
  ];
  var EXPLORE_TABS = [['repositories', 'Repositories', 'explore.html'], ['gists', 'Gists', 'gists.html']];

  function repoSheet() {
    var current = REPO_TABS.filter(function (t) { return t[0] === repoTab; })[0];
    var name = current ? current[1] : 'Repository menu';
    return '<div class="sm:hidden px-4 py-1"><button type="button" data-repo-sheet-open aria-haspopup="dialog" aria-controls="repo-sheet" aria-expanded="false" ' +
      'class="h-10 px-2 inline-flex items-center gap-2 rounded-md text-sm font-medium hover:bg-accent">' +
      (current ? svg(current[0], 16) : '') + '<span><span class="sr-only">Repository section: </span>' + name + '</span>' + (current ? count(current[3], name) : '') +
      '<svg class="text-muted-foreground" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false"><path d="M6 9l6 6 6-6"/></svg></button>' +
      '<dialog id="repo-sheet" aria-labelledby="repo-sheet-title" class="sm:hidden fixed inset-x-0 top-auto bottom-0 m-0 w-full max-w-none max-h-[85dvh] overflow-y-auto overscroll-contain ' +
      'rounded-t-xl border border-b-0 border-border bg-popover text-popover-foreground shadow-2xl backdrop:bg-black/50 ' +
      'transition-transform duration-200 starting:open:translate-y-full motion-reduce:transition-none">' +
      '<div class="sticky top-0 z-10 flex items-center justify-between h-12 pl-5 pr-3 bg-popover border-b border-border">' +
      '<h2 id="repo-sheet-title" class="text-sm font-medium truncate">Repository menu</h2>' +
      '<button type="button" data-repo-sheet-close class="h-10 w-10 grid place-items-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground" aria-label="Close repository menu">' +
      '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true" focusable="false"><path d="M18 6L6 18M6 6l12 12"/></svg></button></div>' +
      '<nav aria-label="Repository sections" class="flex flex-col p-2 pb-[calc(0.5rem+env(safe-area-inset-bottom))]">' + REPO_TABS.map(function (t) {
        return '<a href="' + t[2] + '"' + (t[0] === repoTab ? ' aria-current="page" autofocus' : '') + ' class="min-h-11 px-3 flex items-center gap-3 rounded-md text-sm text-muted-foreground hover:bg-accent hover:text-foreground ' +
          'aria-[current=page]:bg-accent aria-[current=page]:font-medium aria-[current=page]:text-foreground">' + svg(t[0], 16) + '<span class="flex-1">' + t[1] + '</span>' + count(t[3], t[1]) + '</a>';
      }).join('') + '</nav></dialog></div>';
  }

  var subnav = '';
  if (repoTab) {
    subnav = repoSheet() + '<nav data-scroll-strip aria-label="Repository sections" class="max-sm:hidden ' + SUBNAV_CLS + '">' + REPO_TABS.map(function (t) {
      return tab(t[0], svg(t[0], 14) + ' ' + t[1] + count(t[3], t[1]), t[2], t[0] === repoTab, t[4]);
    }).join('') + '</nav>';
  } else if (orgTab) {
    subnav = '<nav data-scroll-strip aria-label="Organization" class="' + SUBNAV_CLS + '">' + ORG_TABS.map(function (t) {
      return tab(t[0], t[1] + count(t[3], t[1]), t[2], t[0] === orgTab, t[4]);
    }).join('') + '</nav>';
  } else if (exploreTab) {
    subnav = '<nav data-scroll-strip aria-label="Explore" class="' + SUBNAV_CLS + '">' + EXPLORE_TABS.map(function (t) {
      return tab(t[0], t[1], t[2], t[0] === exploreTab);
    }).join('') + '</nav>';
  } else if (accountTab) {
    subnav = '<nav data-scroll-strip aria-label="Primary" class="' + SUBNAV_CLS + '">' + ACCOUNT_TABS.map(function (t) {
      return tab(t[0], t[1] + count(t[3], t[1]), t[2], t[0] === accountTab, t[4]);
    }).join('') + '</nav>';
  }

  var header =
    '<header role="banner" class="border-b border-border"><div class="max-w-[1400px] mx-auto px-6 h-12 flex items-center gap-2 sm:gap-3">' +
    '<a href="home.html" class="flex items-center" aria-label="Cloudzilla, home">' +
    '<svg width="22" height="22" viewBox="0 0 32 32" aria-hidden="true" focusable="false"><path fill="currentColor" d="M10.5 8.5A5.5 5.5 0 0 1 21.5 8.5ZM23.5 10.5A5.5 5.5 0 0 1 23.5 21.5ZM21.5 23.5A5.5 5.5 0 0 1 10.5 23.5ZM8.5 21.5A5.5 5.5 0 0 1 8.5 10.5Z"></path><rect x="10.2" y="10.2" width="11.6" height="11.6" rx="1.2" fill="currentColor"></rect></svg></a>' +
    workspaceBlock + repoBlock +
    '<a href="explore.html" class="hidden lg:inline-flex items-center gap-1.5 h-7 px-2.5 rounded-full border border-border text-sm font-medium text-foreground hover:bg-accent hover:border-border-strong' + (exploreTab ? ' bg-accent' : '') + '">' + '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" aria-hidden="true" focusable="false"><circle cx="12" cy="12" r="9"></circle><path d="M15.5 8.5l-2 5-5 2 2-5 5-2z"></path></svg>Explore</a>' +
    '<nav aria-label="Account" class="ml-auto flex items-center gap-1">' + search + searchIcon + createMenu + (anon ? '' : bell) + themeToggle +
    (anon ? anonLinks : userMenu) + '</nav></div>' + subnav + '</header>';

  var footer =
    '<footer role="contentinfo" class="mt-20 w-full max-w-[1400px] mx-auto px-6 text-xs text-muted-foreground">' +
    '<div class="border-t border-border py-6 flex max-sm:flex-col sm:items-center justify-between gap-3"><p class="font-mono whitespace-nowrap">cloudzilla / v0.8.0-92-g6e11e609</p>' +
    '<nav aria-label="Footer"><ul class="flex gap-4 list-none"><li><a href="' + DOCS_URL + '" target="_blank" rel="noopener" class="hover:text-foreground">Docs</a></li>' +
    '<li><a href="' + API_URL + '" target="_blank" rel="noopener" class="hover:text-foreground">API</a></li>' +
    '<li><a href="' + CHANGELOG_URL + '" target="_blank" rel="noopener" class="hover:text-foreground">Changelog</a></li>' +
    '<li><a href="terms.html" class="hover:text-foreground">Terms</a></li></ul></nav></div></footer>';

  function parse(html) {
    return new DOMParser().parseFromString(html, 'text/html').body.firstChild;
  }
  var adminBanner =
    '<div role="status" class="border-b border-warning/40 bg-warning/10 text-sm">' +
    '<form method="GET" action="admin_mode.html" class="max-w-[1400px] mx-auto px-6 py-2 flex flex-wrap items-center gap-x-3 gap-y-1">' +
    '<span class="font-medium text-warning">Acting as instance admin</span>' +
    '<span class="text-muted-foreground">· expires <time datetime="2026-11-07T15:32:00Z">15:32 UTC</time> (in 2 hours) ·</span>' +
    '<button type="submit" class="underline underline-offset-2 hover:no-underline">Leave admin mode</button></form></div>';
  if (mount) {
    var headerNode = parse(header);
    mount.replaceWith(headerNode);
    if (adminMode) headerNode.insertAdjacentHTML('afterend', adminBanner);
    var repoDialog = headerNode.querySelector('#repo-sheet');
    if (repoDialog) {
      var repoButton = headerNode.querySelector('[data-repo-sheet-open]');
      repoButton.addEventListener('click', function () { repoDialog.showModal(); repoButton.setAttribute('aria-expanded', 'true'); });
      repoDialog.addEventListener('close', function () { repoButton.setAttribute('aria-expanded', 'false'); });
      repoDialog.addEventListener('click', function (e) {
        if (e.target === repoDialog || e.target.closest('[data-repo-sheet-close]')) repoDialog.close();
      });
      matchMedia('(min-width: 40rem)').addEventListener('change', function (e) { if (e.matches) repoDialog.close(); });
    }
  }
  function mountFooter() {
    var m = document.getElementById('cz-footer');
    if (m) m.replaceWith(parse(footer));
  }
  var PROFILE_TABS = [
    ['overview', 'Overview', 'profile.html'], ['repositories', 'Repositories', 'profile.html?tab=repositories', 14],
    ['packages', 'Packages', 'owner_packages.html', 4], ['stars', 'Stars', 'profile.html?tab=stars', 6],
    ['gists', 'Gists', 'profile.html?tab=gists', 3], ['settings', 'Settings', 'account_settings.html', 0],
  ];
  var OWNER_TAB_CLS = 'relative shrink-0 inline-flex items-center gap-1.5 h-11 whitespace-nowrap rounded-sm text-muted-foreground hover:text-foreground ' +
    'focus-visible:-outline-offset-2 aria-[current=page]:font-medium aria-[current=page]:text-foreground ' +
    'after:absolute after:inset-x-0 after:bottom-0 after:h-0.5 hover:after:bg-border-strong aria-[current=page]:after:bg-foreground';
  var BADGE = '<span class="inline-flex items-center h-[22px] px-2 rounded-full border text-xs font-medium border-foreground/25 text-foreground">';
  var OWNER_BTN = 'inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-md font-medium transition-colors h-8 px-3 text-[13px] ';
  // Pages write it inline, since their scripts reach into it: document.write(czOwnerHead('org', 'teams')). counts replaces
  // a tab's count.
  window.czOwnerHead = function (kind, active, counts) {
    var org = kind === 'org';
    var name = org
      ? '<h1 id="org-name" class="text-2xl font-semibold tracking-tight">Acme Corporation</h1><span class="text-sm text-muted-foreground">@acme-corp</span><span id="org-role" class="inline-flex self-center">' + BADGE + 'Owner</span></span>'
      : '<h1 id="profile-name" class="text-2xl font-semibold tracking-tight">mkappworks</h1><span class="inline-flex self-center">' + BADGE + 'Superadmin</span></span>';
    var actions = org ? '' :
      '<div id="own-actions" class="shrink-0"><button type="button" id="share-btn" class="' + OWNER_BTN + 'border border-input bg-card hover:bg-accent hover:text-accent-foreground">' +
      '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" aria-hidden="true" focusable="false"><path d="M4 12v8a2 2 0 002 2h12a2 2 0 002-2v-8M16 6l-4-4-4 4M12 2v13"></path></svg><span>Share</span></button></div>' +
      '<div id="follow-mkappworks" class="shrink-0" data-follow hidden><button type="button" aria-pressed="false" class="' + OWNER_BTN + 'bg-primary text-primary-foreground hover:bg-primary/90">Follow</button></div>';
    return '<div class="pt-2"><section class="flex items-start gap-4" aria-labelledby="' + (org ? 'org' : 'profile') + '-name">' +
      '<span class="inline-grid place-items-center shrink-0 ' + (org ? 'rounded-[8px]' : 'rounded-full') + ' bg-muted border border-border font-medium text-muted-foreground h-12 w-12 sm:h-14 sm:w-14 text-lg" role="img" aria-label="' + (org ? 'acme-corp' : 'mkappworks') + '">' + (org ? 'A' : 'M') + '</span>' +
      '<div class="min-w-0 flex-1"><div class="flex flex-wrap items-baseline gap-x-2.5 gap-y-1">' + name + '</div>' +
      '<p class="mt-1 text-sm text-muted-foreground max-w-2xl">' + (org ? 'Building developer tooling for teams that ship daily. Open source first.' : 'Building Cloudzilla, a self-hosted Git forge. Go, HTMX and too much Tailwind.') + '</p></div>' + actions + '</section>' +
      '<nav data-scroll-strip aria-label="' + (org ? 'Organization' : 'Profile sections') + '" class="mt-4 flex items-center gap-6 text-sm border-b border-border overflow-x-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">' +
      (org ? ORG_TABS : PROFILE_TABS).map(function (t) {
        var n = (counts || {})[t[0]] || t[3];
        return '<a href="' + t[2] + '" data-tab="' + t[0] + '"' + (t[0] === active ? ' aria-current="page"' : '') + ' class="' + OWNER_TAB_CLS + (t[0] === 'settings' ? ' ml-auto' : '') + '">' + t[1] +
          (n ? '<span class="text-xs font-normal tabular-nums text-muted-foreground">' + n + '</span>' : '') + '</a>';
      }).join('') + '</nav></div>';
  };
  // Most pages load this script above their footer mount, which doesn't exist yet.
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', mountFooter);
  else mountFooter();

  // The real fragment (search_suggestions.templ) has no issue or code rows either.
  var SUGGEST = {
    repo: [
      ['mkappworks/cloudzilla', 'Self-hosted git forge', 'repo.html', false],
      ['mkappworks/benchlabs-site', 'Marketing site for Bench Labs', 'repo.html', false],
      ['mkappworks/go-service-starter', 'Opinionated Go service template', 'repo.html', true],
      ['acme-corp/oauth-proxy', 'Reverse proxy that fronts apps with OAuth 2.0', 'repo.html', false],
      ['stitch-labs/htmx-kit', 'Tiny HTMX component toolkit', 'repo.html', false],
      ['openforge/runner', 'Sandboxed CI runner', 'repo.html', false],
    ],
    user: [['malith', '', 'profile.html'], ['daisy', '', 'profile.html'], ['kiyo', '', 'profile.html'],
      ['rhea', '', 'profile.html'], ['oauth-bot', '', 'profile.html']],
    org: [['acme-corp', 'Acme Corp', 'org_profile.html'], ['stitch-labs', 'Stitch Labs', 'org_profile.html'],
      ['openforge', 'Open Forge', 'org_profile.html']],
  };
  var SUGGEST_LABEL = { repo: 'Repositories', user: 'Users', org: 'Organizations' };
  var BOOK = '<svg class="shrink-0 text-muted-foreground" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><path d="M4 19.5A2.5 2.5 0 016.5 17H20"/><path d="M6.5 2H20v20H6.5A2.5 2.5 0 014 19.5v-15A2.5 2.5 0 016.5 2z"/></svg>';
  var SUGGEST_ROW = 'flex items-center gap-2 px-3 py-1.5 text-[13px] hover:bg-accent aria-selected:bg-accent';
  function escHtml(t) {
    var d = document.createElement('div');
    d.textContent = t;
    return d.innerHTML;
  }
  function initialsOf(n) {
    var w = n.trim().split(/\s+/);
    return w[0] ? (w.length > 1 ? w[0][0] + w[w.length - 1][0] : w[0][0]).toUpperCase() : '?';
  }

  // Pages with their own search box (search.html) attach the same behaviour: czAttachSuggest(input, panel).
  function attachSuggest(input, panel) {
    var active = -1;
    function isOpen() { return !panel.classList.contains('hidden'); }
    function setOpen(open) {
      panel.classList.toggle('hidden', !open);
      input.setAttribute('aria-expanded', open ? 'true' : 'false');
      if (!open) { active = -1; input.removeAttribute('aria-activedescendant'); }
    }
    function options() { return panel.querySelectorAll('[data-suggest-item]'); }
    function highlight(i) {
      active = i;
      options().forEach(function (a, n) { a.setAttribute('aria-selected', n === i ? 'true' : 'false'); });
      if (i >= 0) input.setAttribute('aria-activedescendant', panel.id + '-' + i);
      else input.removeAttribute('aria-activedescendant');
    }
    function render() {
      var q = input.value.trim();
      if (q.length < 2) { panel.innerHTML = ''; setOpen(false); return; }
      var needle = q.toLowerCase();
      var rows = [];
      ['repo', 'user', 'org'].forEach(function (kind) {
        SUGGEST[kind].forEach(function (r) {
          if (r[0].toLowerCase().indexOf(needle) < 0) return;
          rows.push({ kind: kind, title: r[0], detail: r[1], href: r[2], priv: kind === 'repo' && r[3] });
        });
      });
      var html = '<div role="listbox" aria-label="Search suggestions" class="py-1">';
      rows.forEach(function (r, i) {
        if (i === 0 || rows[i - 1].kind !== r.kind) {
          html += '<div role="presentation" class="px-3 pt-1.5 pb-0.5 text-xs uppercase tracking-wide text-muted-foreground">' + SUGGEST_LABEL[r.kind] + '</div>';
        }
        html += '<a id="' + panel.id + '-' + i + '" role="option" aria-selected="false" data-suggest-item href="' + r.href + '" class="' + SUGGEST_ROW + '">' +
          (r.kind === 'repo' ? BOOK : '<span class="inline-grid place-items-center ' + (r.kind === 'org' ? 'rounded-sm' : 'rounded-full') + ' bg-muted border border-border font-medium text-muted-foreground h-5 w-5 text-[10px]" aria-hidden="true">' + escHtml(initialsOf(r.title)) + '</span>') +
          '<span class="shrink-0 truncate font-medium max-w-[65%]">' + escHtml(r.title) + '</span>' +
          (r.priv ? '<span class="inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-full border font-medium h-[22px] px-2 text-xs border-foreground/25 text-foreground"><svg class="shrink-0" width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><rect x="5" y="11" width="14" height="10" rx="2"></rect><path d="M8 11V7a4 4 0 018 0v4"></path></svg>Private</span>' : '') +
          (r.detail ? '<span class="truncate text-muted-foreground">' + escHtml(r.detail) + '</span>' : '') + '</a>';
      });
      html += '<a id="' + panel.id + '-' + rows.length + '" role="option" aria-selected="false" data-suggest-item href="search.html?q=' + encodeURIComponent(q) +
        '" class="' + SUGGEST_ROW + ' border-t border-border text-muted-foreground">' +
        '<svg class="shrink-0" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><circle cx="11" cy="11" r="7"/><path d="M21 21l-4.3-4.3"/></svg>' +
        '<span class="truncate">Search for “' + escHtml(q) + '”</span></a></div>';
      panel.innerHTML = html;
      active = -1;
      setOpen(true);
      document.dispatchEvent(new CustomEvent('cz-suggest-opened', { detail: panel }));
    }
    function move(delta) {
      var n = options().length;
      if (!n) return;
      setOpen(true);
      highlight(active < 0 ? (delta > 0 ? 0 : n - 1) : (active + delta + n) % n);
      options()[active].scrollIntoView({ block: 'nearest' });
    }
    input.addEventListener('input', render);
    input.addEventListener('focus', function () { if (options().length) setOpen(true); });
    input.addEventListener('keydown', function (e) {
      if (e.key === 'ArrowDown') { e.preventDefault(); move(1); }
      else if (e.key === 'ArrowUp') { e.preventDefault(); move(-1); }
      else if (e.key === 'Enter') {
        // Nothing highlighted: Enter submits the form.
        if (isOpen() && active >= 0) { e.preventDefault(); options()[active].click(); }
      } else if (e.key === 'Escape' && isOpen()) { e.preventDefault(); setOpen(false); }
    });
    panel.addEventListener('mouseover', function (e) {
      var a = e.target.closest && e.target.closest('[data-suggest-item]');
      if (a) highlight(Array.prototype.indexOf.call(options(), a));
    });
    document.addEventListener('click', function (e) {
      if (isOpen() && !input.contains(e.target) && !panel.contains(e.target)) setOpen(false);
    });
    // The topnav and the results page each have a box; only one list shows at a time.
    document.addEventListener('cz-suggest-opened', function (e) { if (e.detail !== panel) setOpen(false); });
    return { close: function () { panel.innerHTML = ''; setOpen(false); } };
  }
  window.czAttachSuggest = attachSuggest;

  // Theme: same storage key and class polarity as the layout's bootstrap (dark by default, `light` opts out).
  var root = document.documentElement;
  // highlight.DefaultLight and DefaultDark: code-themes.css keys its .hl colours off these attributes.
  if (!root.dataset.codeLight) root.dataset.codeLight = 'github';
  if (!root.dataset.codeDark) root.dataset.codeDark = 'github-dark';
  var toggle = document.getElementById('theme-toggle');
  try {
    var saved = localStorage.getItem('cz-theme');
    if (saved === 'light' || (!saved && window.matchMedia('(prefers-color-scheme: light)').matches)) {
      root.classList.remove('dark');
      root.classList.add('light');
    }
  } catch (e) { /* storage blocked */ }
  function syncPictures(light) {
    document.querySelectorAll('.prose picture > source[media]').forEach(function (source) {
      source.dataset.media = source.dataset.media || source.media;
      source.media = source.dataset.media.replace(/\(\s*prefers-color-scheme\s*:\s*(light|dark)\s*\)/gi, function (_, scheme) {
        return (scheme.toLowerCase() === 'light') === light ? '(min-width: 0)' : '(max-width: 0)';
      });
    });
  }
  function syncToggle() {
    var light = root.classList.contains('light');
    syncPictures(light);
    if (!toggle) return;
    toggle.setAttribute('aria-pressed', light ? 'true' : 'false');
    toggle.setAttribute('aria-label', light ? 'Switch to dark theme' : 'Switch to light theme');
    toggle.title = toggle.getAttribute('aria-label');
    toggle.querySelector('.dark-only').classList.toggle('hidden', light);
    toggle.querySelector('.light-only').classList.toggle('hidden', !light);
  }
  document.addEventListener('keydown', function (e) {
    if ((e.metaKey || e.ctrlKey) && e.shiftKey && e.key.toLowerCase() === 'l' && toggle) {
      e.preventDefault();
      toggle.click();
    }
  });
  if (toggle) {
    toggle.addEventListener('click', function () {
      var light = !root.classList.contains('light');
      root.classList.toggle('light', light);
      root.classList.toggle('dark', !light);
      try { localStorage.setItem('cz-theme', light ? 'light' : 'dark'); } catch (e) { /* storage blocked */ }
      syncToggle();
    });
  }
  syncToggle();

  // Dropdowns: `<div data-dropdown><button/><div role="menu" class="hidden"/></div>`, one open at a time; click
  // outside or Escape closes. Pages with their own menu script mark the trigger `data-dropdown-btn`; those are left alone.
  function managed(d) {
    return !d.querySelector('[data-dropdown-btn]') && d.querySelector(':scope > [role=menu]');
  }
  function closeAll(except) {
    document.querySelectorAll('[data-dropdown], [data-shell-menu]').forEach(function (d) {
      var panel = managed(d);
      if (!panel || d === except || panel.classList.contains('hidden')) return;
      panel.classList.add('hidden');
      d.querySelector(':scope > button').setAttribute('aria-expanded', 'false');
    });
  }
  document.addEventListener('click', function (e) {
    var wrap = e.target.closest && e.target.closest('[data-dropdown], [data-shell-menu]');
    if (wrap && !managed(wrap)) wrap = null;
    var onTrigger = wrap && e.target.closest('[data-dropdown] > button, [data-shell-menu] > button');
    var insidePanel = wrap && !onTrigger && !e.target.closest('a') && e.target.closest('[role=menu]');
    closeAll(onTrigger || insidePanel ? wrap : null);
    if (onTrigger) {
      var open = managed(wrap).classList.toggle('hidden') === false;
      onTrigger.setAttribute('aria-expanded', open ? 'true' : 'false');
      var field = open && managed(wrap).querySelector('[data-switcher-filter]');
      if (field) { field.value = ''; applyFilter(field); field.focus(); }
    }
  });

  function applyFilter(field) {
    var panel = field.closest('[role=menu]');
    var t = field.value.trim().toLowerCase();
    var shown = 0, hits = 0;
    panel.querySelectorAll('[data-switcher-item]').forEach(function (a) {
      var match = a.dataset.name.toLowerCase().indexOf(t) !== -1;
      if (match) hits++;
      var show = match && shown < SWITCHER_LIMIT;
      if (show) shown++;
      a.classList.toggle('hidden', !show);
    });
    panel.querySelector('[data-switcher-empty]').classList.toggle('hidden', hits > 0);
    var all = panel.querySelector('[data-switcher-all]');
    all.textContent = t ? (hits === 1 ? 'View 1 match' : 'View all ' + hits + ' matches') : all.dataset.label;
    if (all.dataset.base) all.href = all.dataset.base + (t ? '&q=' + encodeURIComponent(t) : '');
  }
  document.addEventListener('input', function (e) {
    if (e.target.matches && e.target.matches('[data-switcher-filter]')) applyFilter(e.target);
  });
  // Capture phase: Escape in a non-empty field clears it before the document-level Escape closes the menu.
  document.addEventListener('keydown', function (e) {
    var panel = e.target.closest && e.target.closest('[data-shell-menu] > [role=menu]');
    if (!panel || !panel.querySelector('[data-switcher-filter]')) return;
    var field = panel.querySelector('[data-switcher-filter]');
    var els = Array.prototype.filter.call(panel.querySelectorAll('[data-switcher-filter], a[role=menuitem]'),
      function (x) { return !x.classList.contains('hidden'); });
    if (e.key === 'Escape' && e.target === field && field.value) {
      e.preventDefault(); e.stopPropagation();
      field.value = ''; applyFilter(field);
    } else if (e.key === 'Enter' && e.target === field && els[1]) {
      e.preventDefault(); els[1].click();
    } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      var i = els.indexOf(document.activeElement);
      els[(i + (e.key === 'ArrowDown' ? 1 : -1) + els.length) % els.length].focus();
    }
  }, true);
  document.addEventListener('keydown', function (e) { if (e.key === 'Escape') closeAll(null); });

  document.addEventListener('click', function (e) {
    var b = e.target.closest && e.target.closest('[data-copy-source], [data-copy-text]');
    if (!b) return;
    var src = document.getElementById(b.dataset.copySource);
    var text = b.dataset.copyText !== undefined ? b.dataset.copyText : src && (src.dataset.copy || src.value || src.innerText).trim();
    window.czCopy(text, src).then(function (ok) { if (ok) copied(b); });
  });
  function copied(b) {
    var c = b.querySelector('[data-icon-copy]'), d = b.querySelector('[data-icon-done]');
    var what = (b.getAttribute('aria-label') || 'Copy').replace(/^Copy /, '');
    var word = b.querySelector('[data-copy-word]');
    if (word) {
      word.textContent = 'Copied'; c.toggleAttribute('hidden', true); d.toggleAttribute('hidden', false); b.classList.replace('text-muted-foreground', 'text-success');
      clearTimeout(b._copied);
      b._copied = setTimeout(function () { word.textContent = 'Copy'; c.toggleAttribute('hidden', false); d.toggleAttribute('hidden', true); b.classList.replace('text-success', 'text-muted-foreground'); }, 2000);
      return;
    }
    toast('Copied ' + what);
    c.toggleAttribute('hidden', true); d.toggleAttribute('hidden', false); b.classList.add('text-success');
    clearTimeout(b._copied);
    b._copied = setTimeout(function () {
      c.toggleAttribute('hidden', false); d.toggleAttribute('hidden', true); b.classList.remove('text-success');
    }, 2000);
  }

  // Anything left unwired says so instead of failing silently: a `#` link or a button that changed nothing on the
  // page gets a toast. Editor toolbars and copy buttons act on text or the clipboard, which isn't a DOM change.
  function toast(text) {
    var t = document.createElement('div');
    t.setAttribute('role', 'status');
    t.className = 'fixed bottom-4 right-4 z-[100] max-w-sm rounded-md border border-border bg-popover px-3 py-2 ' +
      'text-sm text-popover-foreground shadow-md';
    t.textContent = text;
    document.body.appendChild(t);
    setTimeout(function () { t.remove(); }, 2600);
  }
  window.czToast = toast;
  // components.ToastContainer: copy.js reports a refused copy through the toast event.
  document.addEventListener('toast', function (e) {
    var d = e.detail, t = document.createElement('div');
    t.className = 'fixed top-5 left-1/2 w-max max-w-[calc(100vw-2rem)] -translate-x-1/2 z-[100] flex items-center gap-2 rounded-lg border border-border-strong bg-popover px-3.5 py-2.5 text-[13px] text-popover-foreground shadow-lg';
    t.setAttribute('role', 'status');
    t.innerHTML = '<svg class="shrink-0 text-destructive" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" aria-hidden="true"><path d="M18 6L6 18M6 6l12 12"></path></svg>' +
      '<span class="min-w-0"><span></span><code data-toast-text hidden class="block font-mono text-[12px] select-all [overflow-wrap:anywhere]"></code></span>' +
      '<button type="button" aria-label="Dismiss notification" title="Dismiss notification" class="-mr-1 ml-1 shrink-0 inline-grid h-6 w-6 place-items-center rounded-sm text-muted-foreground hover:text-foreground"><svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" aria-hidden="true"><path d="M18 6L6 18M6 6l12 12"></path></svg></button>';
    t.querySelector('span span').textContent = d.message;
    var code = t.querySelector('code');
    if (d.text) { code.textContent = d.text; code.hidden = false; } else code.remove();
    t.querySelector('button').addEventListener('click', function () { t.remove(); });
    document.body.appendChild(t);
    if (d.duration !== 0) setTimeout(function () { t.remove(); }, 8000);
  });
  // The click listener below runs in the capture phase: a target's own handler would otherwise change the page, and
  // the observer would count it, before the baseline is taken.
  var changes = 0;
  new MutationObserver(function (l) { changes += l.length; }).observe(document.body, {
    subtree: true, attributes: true, childList: true, characterData: true,
  });
  document.addEventListener('click', function (e) {
    var el = e.target.closest && e.target.closest('a[href="#"], button, [role=button]');
    if (!el || el.disabled || el.closest('[data-md-editor], [data-md-action]') || el.hasAttribute('data-md-action')) return;
    if (el.matches('button[type=submit], [type=reset]') || el.closest('form[method=dialog]')) return;
    if (/^(copy|bold|italic|code|insert link)/i.test((el.getAttribute('aria-label') || el.textContent).trim())) return;
    var seen = changes;
    var label = (el.getAttribute('aria-label') || el.textContent || '').replace(/\s+/g, ' ').trim().slice(0, 40);
    setTimeout(function () {
      if (changes === seen) toast((label ? '“' + label + '”' : 'This control') + ' isn’t wired up in the mock.');
    }, 60);
  }, true);

  // ⌘K palette: sample data stands in for /search/palette and /search/palette/files; the modes, scope and keys are the spec's.
  (function () {
    var KIND_ICON = { repo: 'code', issue: 'issues', pr: 'pull_requests', user: 'user', org: 'org', file: 'code', recent: 'clock' };
    var PAL = {
      recent: anon ? [] : [
        ['repo', 'mkappworks/cloudzilla', 'repo.html', 'Repository'],
        ['issue', 'Palette ignores swapped rows', 'issue_detail.html', '#351 · mkappworks/cloudzilla'],
        ['pr', 'S3-only object storage', 'pr.html', '#349 · mkappworks/cloudzilla'],
        ['repo', 'northwind/billing-api', 'repo.html', 'Repository'],
      ],
      repos: [
        ['repo', 'mkappworks/cloudzilla', 'repo.html', 'Self-hosted git forge'],
        ['repo', 'mkappworks/cloudzilla-runner', 'repo.html', 'CI runner'],
        ['repo', 'acme-corp/storage-tools', 'repo.html', 'S3 helpers'],
        ['repo', 'acme-corp/billing', 'repo.html', 'Invoices and plans'],
      ],
      items: [
        ['issue', 'Palette ignores swapped rows', 'issue_detail.html', '#351', 'mkappworks/cloudzilla'],
        ['pr', 'Add LDAP group mapping', 'pr.html', '#347', 'mkappworks/cloudzilla'],
        ['pr', 'S3-only object storage', 'pr.html', '#349', 'mkappworks/cloudzilla'],
        ['issue', 'Storage quota off by one', 'issue_detail.html', '#212', 'acme-corp/storage-tools'],
        ['issue', 'Billing export times out', 'issue_detail.html', '#18', 'acme-corp/billing'],
      ],
      people: [
        ['user', 'mkappworks', 'profile.html', ''], ['user', 'mariam', 'profile.html', ''],
        ['org', 'acme-corp', 'org_profile.html', 'Organization'], ['org', 'stitch-labs', 'org_profile.html', 'Organization'],
      ],
      files: ['internal/service/search_service.go', 'internal/store/search_store.go', 'internal/view/components/command.templ',
        'cmd/server/frontend/static/topnav-search.js', 'docs/storage.md', 'README.md']
        .map(function (f) { return ['file', f, 'blob.html?path=' + f, '']; }),
    };
    // Navigation only: creating lives in the + menu.
    var commands = [];
    if (repoTab) {
      // Tab on these rows enters the matching prefix mode inside the repository.
      var TAB_MODE = { issues: '#', pull_requests: '#', code: '/' };
      REPO_TABS.forEach(function (t) { commands.push(['cmd', t[1], t[2], owner + '/' + repo, t[0], TAB_MODE[t[0]] || '']); });
    }
    commands.push(['cmd', 'Home', 'home.html', '', 'code'], ['cmd', 'Explore', 'explore.html', '', 'star']);
    if (!anon) {
      commands.push(['cmd', 'Notifications', 'notifications.html', '', 'clock'], ['cmd', 'Your profile', 'profile.html', '', 'user'],
        ['cmd', 'Your repositories', 'my_repositories.html', '', 'code'], ['cmd', 'Your pull requests', 'my_pulls.html', '', 'pull_requests', '#', true],
        ['cmd', 'Your issues', 'my_issues.html', '', 'issues', '#', true], ['cmd', 'Settings', 'account_settings.html', '', 'settings']);
    }
    commands.push(['cmd', 'Toggle theme', '#theme', '⌘⇧L', 'settings']);

    // 'Label|link|other names', as internal/view/sections.go lists them.
    var SECTIONS = [
      ['Repository settings', 'settings.html', repoTab && !anon && !viewing, [
        'General|#general|description, homepage, website, default branch', 'Repository name|#rename|rename',
        'Settings file|#settings-file|import, export, JSON, copy settings', 'Access|#access|features, issues, discussions, projects, wiki, code navigation',
        'Pull requests|#pull-requests|merge, squash, rebase, fast-forward, delete branch',
        'Collaborators|#collaborators|members, people, teams, permissions, invite, share',
        'Contributions|#contributions|contributors, who can contribute, limits, approve, block, ban', 'Deploy keys|#deploy-keys|SSH key',
        'Labels|#labels|issue labels', 'Branch protection|#branches|protected branches, branch rules, required reviews, status checks, merge queue',
        'Tag protection|#tags|protected tags, tag rules', 'Push rules|#push-rules|commit message, file size',
        'Webhooks|#webhooks|hooks, integrations, events', 'Push mirrors|#push-mirrors|backup, sync, replicate',
        'Secret scanning|#secret-scanning|leaked secrets, push protection, credentials, custom rules', 'CI/CD|#ci|actions, workflows, pipelines',
        'CI/CD secrets|repo_settings_ci.html|variables, environment variables, tokens', 'Environments|repo_settings_ci.html|deployments, staging, production',
        'Caches|repo_settings_ci.html|CI cache, clear cache', 'Runners|#runners|build machines, agents',
        'Template|#template|template repository, starter', 'Visibility|#visibility|public, private', 'Archive|#archive|unarchive, read-only',
        'Transfer ownership|#transfer|move, new owner', 'Delete repository|#delete|remove']],
      ['Security', '', repoTab && !anon && !viewing, ['Secret alerts|security_secrets.html|leaked secrets, credentials',
        'Secret scanning rules|security_rules.html|push protection']],
      ['Insights', '', repoTab, ['Pulse|pulse.html|activity, statistics', 'Contributors|contributors.html|authors, commits, graphs',
        'Dependencies|dependencies.html|packages, libraries']],
      ['Organization settings', 'org_settings.html', ORGS[owner] && !anon, [
        'General|#general|description, avatar, display name', 'Organization name|#rename|rename',
        'Repository defaults|#repo-defaults|base permissions, default branch, visibility', 'Webhooks|#webhooks|hooks, integrations, events',
        'CI/CD|#ci|actions, secrets, variables, runners', 'Packages|#packages|registry, containers, storage', 'Audit log|#audit|history, events, activity',
        'Transfer ownership|#transfer|new owner', 'Delete organization|#delete|remove']],
      ['Organization', '', ORGS[owner] && !anon, ['People|org_profile.html?tab=people|members, invite, roles, owners', 'Teams|org_profile.html?tab=teams|groups']],
      ['Account settings', 'account_settings.html', !anon, [
        'Profile|#profile|name, bio, avatar, picture, company, location', 'Username|#username|rename, handle',
        'Email|#email|addresses, verify, private email, noreply', 'Appearance|#appearance|theme, dark mode, light mode, code colors, syntax highlighting',
        'Keyboard shortcuts|#keyboard|hotkeys, keys', 'Notifications|#notifications|email notifications, digest, alerts',
        'Saved replies|#saved-replies|canned responses, templates', 'Security|#security|sign-in', 'Password|#password|change password',
        'Two-factor authentication|#two-factor|2FA, TOTP, MFA, two-step, authenticator, backup codes',
        'Passkeys|#passkeys|WebAuthn, fingerprint, security key, Touch ID', 'Connected accounts|#connected-accounts|Google, OAuth, social sign-in',
        'Sessions|#sessions|devices, sign out, log out', 'SSH keys|#ssh-keys|public key', 'Signing keys|#signing-keys|GPG, PGP, signed commits, verified',
        'Access tokens|#tokens|personal access token, PAT, API key', 'OAuth apps|#oauth-apps|applications, authorized apps, integrations',
        'Packages|#packages|registry, containers, storage', 'Export your data|#export|download, backup, GDPR', 'Delete account|#delete|close account, remove']],
      ['Admin', 'admin_settings.html', !anon, [
        'Instance settings|#instance-settings|admin settings, sign-up, registration, feature flags', 'Invitations|#invitations|invite users',
        'Terms of service|#terms|legal, policy', 'Recovery contact|#recovery-contact|support, forgotten password',
        'Commit signing|#commit-signing|GPG, signed commits, verified', 'Email verification|#email-verification|verify email',
        'Users|admin_users.html|accounts, members, suspend, superadmin', 'Repositories|admin_repositories.html|all repositories',
        'Organizations|admin_organizations.html|all organizations', 'Audit log|audit_log.html|history, events',
        'Single sign-on|sso_settings.html|SSO, sign-in, identity provider', 'LDAP|sso_settings.html#ldap|Active Directory, directory',
        'SAML 2.0|sso_settings.html#saml|Okta, Entra, identity provider', 'SCIM|sso_settings.html#scim|provisioning',
        'Group mapping|sso_settings.html#groups|SSO groups, roles', 'Access policies|admin_access_policies.html|IP allowlist, network, firewall',
        'Mirrors|admin_mirrors.html|sync', 'Runners|admin_runners.html|CI, build machines',
        'Secret scanning|admin_secret_scanning.html|leaked secrets, push protection, custom rules', 'Admin mode|admin_mode.html|sudo, elevate']],
    ];
    function words(text) { return text.toLowerCase().split(/[^\p{L}\p{N}]+/u).filter(Boolean); }
    var sections = [];
    SECTIONS.forEach(function (place) {
      if (!place[2]) return;
      place[3].forEach(function (line) {
        var f = line.split('|');
        sections.push({ row: ['cmd', f[0], f[1][0] === '#' ? place[1] + f[1] : f[1], place[0], 'settings'], label: words(f[0]), also: words(f[2]), place: words(place[0]),
          scope: /^Org/.test(place[0]) ? owner : /^(Acc|Adm)/.test(place[0]) ? '' : owner + '/' + repo });
      });
    });
    var MAX_SECTIONS = 5;
    // Every typed word must start a word of the row, and one of them a word of its label or other names.
    function sectionRows(t, all) {
      var typed = words(t);
      if (!typed.some(function (w) { return w.length >= 2; })) return [];
      function starts(list) { return function (w) { return list.some(function (x) { return x.indexOf(w) === 0; }); }; }
      var byLabel = [], byOther = [];
      var scope = scopes[level];
      sections.forEach(function (s) {
        // Tab can move the scope to another repository, whose settings the page doesn't list.
        if (scope && s.scope && s.scope !== scope && s.scope.indexOf(scope + '/') && scope.indexOf(s.scope + '/')) return;
        if (!typed.every(starts(s.label.concat(s.also, s.place)))) return;
        if (typed.some(starts(s.label))) byLabel.push(s.row);
        else if (typed.some(starts(s.also))) byOther.push(s.row);
      });
      var rows = byLabel.concat(byOther);
      return all ? rows : rows.slice(0, MAX_SECTIONS);
    }

    var scopes = [''];
    if (repoTab) scopes = ['', owner, owner + '/' + repo];
    else if (owner !== me) scopes = ['', owner];
    var level = scopes.length - 1;
    var active = 0;
    var LIST_PAD = 8; // the list's p-2

    var dlg = parse(
      '<dialog aria-label="Command palette" class="rounded-lg border border-border bg-popover text-popover-foreground p-0 ' +
      'w-[640px] max-w-[calc(100vw-2rem)] mt-[12vh] backdrop:bg-scrim backdrop:backdrop-blur-xs">' +
      '<div class="flex flex-wrap items-center gap-x-2 border-b border-border px-3.5 py-3">' +
      '<span data-pal-chip class="peer hidden shrink-0 max-w-56 truncate rounded-sm border border-border bg-muted px-1.5 py-0.5 text-xs text-muted-foreground max-sm:order-first max-sm:mb-2 max-sm:max-w-full"></span>' +
      '<span class="basis-full sm:hidden max-sm:order-first peer-[.hidden]:hidden" aria-hidden="true"></span>' +
      '<svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" class="shrink-0 text-muted-foreground sm:-order-1" aria-hidden="true"><circle cx="7" cy="7" r="5"/><path d="M14 14l-3-3"/></svg>' +
      '<input data-pal-input type="text" role="combobox" aria-expanded="true" aria-controls="pal-list" aria-autocomplete="list" ' +
      'autocomplete="off" spellcheck="false" aria-label="Search or jump to" class="min-w-0 flex-1 bg-transparent text-sm outline-hidden placeholder:text-muted-foreground" />' +
      '<kbd class="max-sm:hidden rounded-sm border border-border px-1.5 py-0.5 text-xs font-mono text-muted-foreground">ESC</kbd>' +
      '<button type="button" data-pal-close aria-label="Close" class="sm:hidden -my-1 grid h-8 w-8 shrink-0 place-items-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground"><svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><path d="M6 6l12 12M18 6L6 18"></path></svg></button></div>' +
      '<div id="pal-list" role="listbox" aria-label="Results" class="max-h-[400px] min-h-48 overflow-y-auto scroll-py-2 p-2"></div>' +
      '<div class="flex flex-wrap gap-x-3 gap-y-1 border-t border-border px-3.5 py-2 text-[12px] text-muted-foreground">' +
      '<span><b class="font-mono">#</b> issues &amp; PRs</span><span><b class="font-mono">@</b> people</span>' +
      '<span><b class="font-mono">/</b> files</span><span><b class="font-mono">&gt;</b> pages</span>' +
      '<span class="ml-auto hidden sm:inline">↑↓ move · ↵ open · ⌘↵ new tab · ⇥ search inside · ⌫ widen</span></div></dialog>');
    document.body.appendChild(dlg);
    var input = dlg.querySelector('[data-pal-input]');
    var list = dlg.querySelector('#pal-list');
    var chipEl = dlg.querySelector('[data-pal-chip]');

    function has(row, t) { return (row[1] + ' ' + (row[3] || '')).toLowerCase().indexOf(t) !== -1; }
    function fuzzy(text, t) { var i = 0; text = text.toLowerCase(); for (var c = 0; c < text.length && i < t.length; c++) if (text[c] === t[i]) i++; return i === t.length; }
    function inScope(row) { return !level || (row[4] || '').indexOf(scopes[level]) === 0; }
    function recentIn(r) {
      if (!level) return true;
      var repo = r[0] === 'repo' ? r[1] : (r[3] || '').split(' · ')[1] || '';
      return repo === scopes[level] || repo.indexOf(scopes[level] + '/') === 0;
    }
    function searchTarget(q) {
      if (level === 2) return ['code_search.html?q=' + encodeURIComponent(q), 'Search code in ' + scopes[2]];
      if (level === 1) return ['org_profile.html?tab=repositories&q=' + encodeURIComponent(q), 'Search ' + scopes[1] + '’s repositories'];
      return ['search.html?q=' + encodeURIComponent(q), 'Search all of Cloudzilla'];
    }
    function groups() {
      var v = input.value, p = v && '>#@/'.indexOf(v[0]) !== -1 ? v[0] : '', t = v.slice(p.length).trim().toLowerCase();
      var num = /^\d+$/.test(t);
      var items = PAL.items.filter(function (r) { return inScope(r) && (num ? r[3] === '#' + t : has(r, t)); });
      if (p === '>') return [['Settings', sectionRows(t, true)], ['Pages', commands.filter(function (r) { return has(r, t); })]];
      if (p === '#') return [['Issues and pull requests', items]];
      if (p === '@') return [['People', PAL.people.filter(function (r) { return has(r, t); })]];
      if (p === '/') return level === 2 ? [['Files in ' + scopes[2], PAL.files.filter(function (r) { return fuzzy(r[1], t); })]] : [];
      if (!t) {
        var seen = PAL.recent.filter(recentIn).map(function (r) { return r[1]; });
        var fresh = items.filter(function (r) { return seen.indexOf(r[1]) === -1; });
        return [['Recent', PAL.recent.filter(recentIn)], ['Issues and pull requests', level === 2 ? fresh.slice(0, 5) : []], ['Pages', commands.slice(0, 6)]];
      }
      var g = [['Pages', commands.filter(function (r) { return has(r, t); })]];
      if (t.length >= 2) {
        g.unshift(['Issues and pull requests', items], ['Repositories', PAL.repos.filter(function (r) { return has(r, t); })],
          ['People', PAL.people.filter(function (r) { return has(r, t); })]);
      }
      g.unshift(['Settings', sectionRows(t)]);
      return g;
    }
    // Shortens the list to end on a whole row, so the footer never cuts one in half.
    function fitRows() {
      list.style.maxHeight = '';
      if (list.scrollHeight <= list.clientHeight) return;
      list.style.maxHeight = lastRowEnd(0) + LIST_PAD + 'px';
    }

    function lastRowEnd(top) {
      var origin = list.getBoundingClientRect().top - list.scrollTop;
      var limit = top + list.clientHeight - LIST_PAD;
      var end = limit;
      options().forEach(function (o) {
        var bottom = o.getBoundingClientRect().bottom - origin;
        if (bottom <= limit + 1) end = bottom;
      });
      return end;
    }

    // Moving up aligns the list's top edge, which can leave a cut row at the bottom one.
    function settleRows() {
      if (active === 0) list.scrollTop = 0;
      else list.scrollTop -= list.scrollTop + list.clientHeight - LIST_PAD - lastRowEnd(list.scrollTop);
    }
    // On hover the rows stay where they are, under the pointer.
    function render(hover) {
      chipEl.textContent = scopes[level];
      chipEl.classList.toggle('hidden', !level);
      input.placeholder = ['Search or jump to…', 'Search ' + scopes[1] + '…', 'Search this repository…'][level];
      var gs = groups();
      var q = input.value.replace(/^[>#@/]/, '').trim();
      var searchRow = q !== '' && input.value[0] !== '/' && input.value[0] !== '>';
      // active < 0 means no arrow key since the last edit: highlight an exact name match, else the first row, which is
      // the typed text itself whenever there is one, so Enter searches for it.
      if (active < 0) {
        var i = searchRow ? 1 : 0, exact = -1, ql = q.toLowerCase();
        gs.forEach(function (g) {
          g[1].forEach(function (r) {
            if (exact < 0 && r[0] !== 'cmd' && r[0] !== 'file' &&
              (r[1].toLowerCase() === ql || (r[3] || '').toLowerCase() === '#' + ql)) exact = i;
            i++;
          });
        });
        active = exact >= 0 ? exact : 0;
      }
      var html = '', n = 0;
      if (searchRow) {
        html += '<a id="pal-opt-' + n + '" role="option" aria-selected="' + (n === active) + '" data-pal-i="' + n + '" data-kind="search" ' +
          'href="' + searchTarget(q)[0] + '" class="mb-1 flex items-center gap-2.5 rounded-md px-2 py-2 text-sm aria-selected:bg-accent aria-selected:text-accent-foreground">' +
          '<svg class="shrink-0" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><circle cx="11" cy="11" r="7"/><path d="M21 21l-4.3-4.3"/></svg>' +
          '<span class="truncate">' + escHtml(q) + '</span><span class="ml-auto shrink-0 text-xs text-muted-foreground">' + escHtml(searchTarget(q)[1]) + '</span></a>';
        n++;
      }
      gs.forEach(function (g) {
        if (!g[1].length) return;
        html += '<div role="presentation" class="px-2 py-1.5 text-xs font-medium uppercase tracking-wider text-muted-foreground">' + escHtml(g[0] === 'Recent' && level ? 'Recent in ' + scopes[level] : g[0]) + '</div>';
        g[1].forEach(function (r) {
          var icon = r[0] === 'cmd' ? r[4] : KIND_ICON[r[0]];
          html += '<a id="pal-opt-' + n + '" role="option" aria-selected="' + (n === active) + '" data-pal-i="' + n + '" data-kind="' + r[0] + '" data-title="' + escHtml(r[1]) + '"' +
            (r[0] === 'cmd' && r[5] ? ' data-mode="' + r[5] + '"' + (r[6] ? ' data-everywhere' : '') : '') + ' ' +
            'href="' + r[2] + '" class="flex items-center gap-2.5 rounded-md px-2 py-2 text-sm aria-selected:bg-accent aria-selected:text-accent-foreground">' +
            svg(icon, 14, ' class="shrink-0 text-muted-foreground"') + '<span class="truncate">' + escHtml(r[1]) + '</span>' +
            '<span class="ml-auto shrink-0 text-xs text-muted-foreground">' + escHtml(r[0] === 'cmd' ? r[3] : (r[3] || '')) + '</span></a>';
          n++;
        });
      });
      if (searchRow && n === 1) html += '<div role="presentation" class="px-2 py-2 text-xs text-muted-foreground">No direct matches.</div>';
      if (!n) {
        html = '<div class="p-8 text-center text-sm text-muted-foreground">' +
          (input.value[0] === '/' && level !== 2 ? 'Open a repository to search its files.' : 'No results found.') + '</div>';
      }
      list.innerHTML = html;
      if (!hover) fitRows();
      input.setAttribute('aria-activedescendant', n ? 'pal-opt-' + active : '');
      var cur = list.querySelector('[aria-selected=true]');
      if (cur) cur.scrollIntoView({ block: 'nearest' });
      if (!hover) settleRows();
    }
    function options() { return list.querySelectorAll('[role=option]'); }
    function open(opt, newTab) {
      if (!opt) return;
      if (opt.getAttribute('href') === '#theme') { dlg.close(); document.getElementById('theme-toggle').click(); return; }
      if (newTab) { window.open(opt.href, '_blank'); return; }
      // A section of the page on screen only changes the #anchor, which would leave the palette open over it.
      dlg.close();
      location.href = opt.href;
    }
    input.addEventListener('input', function () { active = -1; render(); });
    input.addEventListener('keydown', function (e) {
      var n = options().length;
      if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && n) {
        e.preventDefault();
        active = (active + (e.key === 'ArrowDown' ? 1 : -1) + n) % n;
        render();
      } else if (e.key === 'Enter') {
        e.preventDefault();
        open(options()[active], e.metaKey || e.ctrlKey);
      } else if (e.key === 'Backspace' && !input.value && level) {
        e.preventDefault();
        level--; active = -1; render();
      } else if (e.key === 'Tab') {
        // Tab searches inside the highlighted row; on a row with nothing inside it must not move focus out of the field.
        e.preventDefault();
        var opt = options()[active];
        if (!opt) return;
        var kind = opt.dataset.kind, title = opt.dataset.title;
        if (opt.dataset.mode) {
          if (opt.hasAttribute('data-everywhere')) level = 0;
          input.value = opt.dataset.mode; active = -1; render();
          return;
        }
        if (kind === 'repo') { scopes = ['', title.split('/')[0], title]; }
        else if (kind === 'user' || kind === 'org') { scopes = ['', title]; }
        else return;
        level = scopes.length - 1; input.value = ''; active = -1; render();
      }
    });
    list.addEventListener('mousemove', function (e) {
      var opt = e.target.closest('[role=option]');
      if (opt && +opt.dataset.palI !== active) { active = +opt.dataset.palI; render(true); }
    });
    list.addEventListener('click', function (e) {
      var opt = e.target.closest('[role=option]');
      if (!opt) return;
      e.preventDefault();
      open(opt, e.metaKey || e.ctrlKey);
    });
    dlg.addEventListener('click', function (e) { if (e.target === dlg || e.target.closest('[data-pal-close]')) dlg.close(); });
    document.addEventListener('keydown', function (e) {
      if (!(e.metaKey || e.ctrlKey) || e.key.toLowerCase() !== 'k') return;
      e.preventDefault();
      if (dlg.open) dlg.close(); else openPalette('');
    });
    // Reset on open, not on close: Chrome can deliver `close` after a quick reopen and wipe the new query.
    function openPalette(q) {
      scopes = repoTab ? ['', owner, owner + '/' + repo] : owner !== me ? ['', owner] : [''];
      level = scopes.length - 1;
      input.value = q; active = -1; render();
      if (!dlg.open) dlg.showModal();
      fitRows();
      settleRows();
      input.focus();
    }
    window.czOpenPalette = openPalette;
    document.querySelectorAll('[data-palette-open]').forEach(function (opener) {
      opener.addEventListener('click', function () { openPalette(''); });
    });
    document.addEventListener('keydown', function (e) {
      if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey || dlg.open) return;
      var t = e.target;
      if (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName)) return;
      e.preventDefault();
      openPalette('');
    });
  })();

  document.addEventListener('submit', function (e) {
    if (e.defaultPrevented || e.target.method === 'dialog') return;
    e.preventDefault();
    toast(e.target.dataset.toast || 'Submitted. The mock stays on this page.');
  });
})();

(function () {
  if (new URLSearchParams(location.search).has('frag')) return;
  var bars = Array.prototype.slice.call(document.querySelectorAll('[aria-label="Mock state"], [data-mock-only]'));
  if (!bars.length) return;
  var keepOpen = bars.some(function (bar) { return bar.hasAttribute('data-mock-keep-open'); });

  var scrim = document.createElement('div');
  scrim.className = 'fixed inset-0 z-[87] max-sm:z-[89] max-sm:bg-black/40 hidden';
  var sheet = document.createElement('div');
  sheet.id = 'mock-sheet';
  sheet.setAttribute('role', 'dialog');
  sheet.setAttribute('aria-label', 'Mock state');
  sheet.className = 'fixed inset-x-0 bottom-0 z-[90] overflow-y-auto border border-border bg-popover text-popover-foreground shadow-2xl ' +
    'transition-transform duration-200 translate-y-full sm:translate-y-2 invisible max-sm:rounded-t-xl max-sm:border-b-0 ' +
    'sm:left-auto sm:right-4 sm:bottom-16 sm:w-[27rem] sm:rounded-xl sm:max-h-[min(36rem,calc(100dvh-5rem))] ' +
    (keepOpen ? 'max-sm:max-h-[45vh]' : 'max-sm:max-h-[70vh]');
  sheet.innerHTML =
    '<div class="sticky top-0 flex items-center justify-between h-12 px-4 bg-popover border-b border-border">' +
    '<span class="text-sm font-medium">Mock state</span>' +
    '<button type="button" data-mock-sheet-close class="h-8 w-8 grid place-items-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground" aria-label="Close mock state">' +
    '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true" focusable="false"><path d="M18 6L6 18M6 6l12 12"/></svg></button></div>' +
    '<div class="p-4 pb-[calc(1rem+env(safe-area-inset-bottom))] flex flex-col gap-3" data-mock-sheet-body></div>';
  var body = sheet.querySelector('[data-mock-sheet-body]');
  bars.forEach(function (bar) {
    bar.style.margin = '0';
    bar.classList.remove('border', 'border-dashed', 'rounded-md', 'px-3', 'py-2');
    body.appendChild(bar);
  });

  var pill = document.createElement('button');
  pill.type = 'button';
  pill.setAttribute('aria-controls', 'mock-sheet');
  pill.setAttribute('aria-expanded', 'false');
  pill.className = 'fixed bottom-4 right-4 z-[88] h-9 pl-3 pr-3.5 rounded-full border border-border bg-popover text-popover-foreground ' +
    'shadow-lg text-[12.5px] flex items-center gap-2 hover:bg-accent';
  pill.innerHTML = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" ' +
    'aria-hidden="true" focusable="false"><path d="M4 6h10M18 6h2M4 12h4M12 12h8M4 18h12M20 18h0"/><circle cx="16" cy="6" r="2"/><circle cx="10" cy="12" r="2"/><circle cx="18" cy="18" r="2"/></svg>' +
    '<span class="text-muted-foreground">Mock state</span><span class="font-medium" data-mock-current></span>';
  var current = pill.querySelector('[data-mock-current]');

  function label() {
    var on = body.querySelectorAll('[role=group]:not([hidden]) [data-mock-name][aria-pressed="true"]');
    if (!on.length) on = body.querySelectorAll('[aria-pressed="true"]');
    current.textContent = Array.prototype.map.call(on, function (b) { return b.textContent.trim(); }).join(' · ');
  }
  function set(open) {
    sheet.classList.toggle('translate-y-full', !open);
    sheet.classList.toggle('sm:translate-y-2', !open);
    sheet.classList.toggle('invisible', !open);
    scrim.classList.toggle('hidden', !open || keepOpen);
    pill.setAttribute('aria-expanded', String(open));
    if (open) sheet.querySelector('[data-mock-sheet-close]').focus();
    else pill.focus();
  }
  pill.addEventListener('click', function () { set(pill.getAttribute('aria-expanded') !== 'true'); });
  scrim.addEventListener('click', function () { set(false); });
  sheet.querySelector('[data-mock-sheet-close]').addEventListener('click', function () { set(false); });
  document.addEventListener('keydown', function (e) { if (e.key === 'Escape' && pill.getAttribute('aria-expanded') === 'true') set(false); });
  // Picking a state closes the sheet so the change is visible; the page's own handler runs first.
  body.addEventListener('click', function (e) {
    if (!e.target.closest('button')) return;
    setTimeout(function () { label(); if (!keepOpen) set(false); }, 0);
  });

  document.addEventListener('mock:state', label);

  document.body.append(scrim, sheet, pill);
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', label);
  else setTimeout(label, 0);
})();

// Mirrors layout/shortcuts.templ and static/shortcuts.js.
(function () {
  var DIALOG = "<dialog id=\"shortcuts-dialog\" aria-labelledby=\"shortcuts-dialog-title\" class=\"rounded-lg border border-border bg-popover text-popover-foreground p-0 w-[640px] max-w-[calc(100vw-2rem)] max-h-[calc(100dvh-2rem)] overflow-y-auto mt-[12vh] mb-auto backdrop:bg-scrim backdrop:backdrop-blur-xs open:animate-in\"><div class=\"sticky top-0 z-10 bg-popover flex items-center justify-between gap-4 px-5 py-4 border-b border-border\"><h2 id=\"shortcuts-dialog-title\" class=\"text-base font-semibold leading-tight\">Keyboard shortcuts</h2><form method=\"dialog\" class=\"contents\"><button type=\"submit\" aria-label=\"Close\" class=\"h-7 w-7 grid place-items-center rounded-md text-muted-foreground hover:text-foreground hover:bg-accent\"><svg width=\"14\" height=\"14\" viewBox=\"0 0 24 24\" fill=\"none\" stroke=\"currentColor\" stroke-width=\"2\" aria-hidden=\"true\" focusable=\"false\"><path d=\"M18 6L6 18M6 6l12 12\"></path></svg></button></form></div><div class=\"px-5 py-4 grid gap-x-8 gap-y-5 sm:grid-cols-2\"><section aria-label=\"Site-wide\"><h3 class=\"mb-2 font-mono text-xs uppercase tracking-wider text-muted-foreground\">Site-wide</h3><dl class=\"flex flex-col gap-1.5\"><div class=\"flex items-center justify-between gap-4\"><dt class=\"text-[13px]\">Search or jump to</dt><dd class=\"flex shrink-0 items-center gap-1\"> <kbd data-shortcut-mod class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">Ctrl</kbd> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">K</kbd><span class=\"px-0.5 text-xs text-muted-foreground\">or</span> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">/</kbd></dd></div><div class=\"flex items-center justify-between gap-4\"><dt class=\"text-[13px]\">Go to issues</dt><dd class=\"flex shrink-0 items-center gap-1\"> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">g</kbd><span class=\"text-xs text-muted-foreground\">then</span> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">i</kbd></dd></div><div class=\"flex items-center justify-between gap-4\"><dt class=\"text-[13px]\">Go to pull requests</dt><dd class=\"flex shrink-0 items-center gap-1\"> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">g</kbd><span class=\"text-xs text-muted-foreground\">then</span> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">p</kbd></dd></div><div class=\"flex items-center justify-between gap-4\"><dt class=\"text-[13px]\">Go to notifications</dt><dd class=\"flex shrink-0 items-center gap-1\"> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">g</kbd><span class=\"text-xs text-muted-foreground\">then</span> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">n</kbd></dd></div><div class=\"flex items-center justify-between gap-4\"><dt class=\"text-[13px]\">Switch light and dark</dt><dd class=\"flex shrink-0 items-center gap-1\"> <kbd data-shortcut-mod class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">Ctrl</kbd> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">Shift</kbd> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">L</kbd></dd></div><div class=\"flex items-center justify-between gap-4\"><dt class=\"text-[13px]\">Show keyboard shortcuts</dt><dd class=\"flex shrink-0 items-center gap-1\"> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">?</kbd></dd></div></dl></section><section data-shortcut-when=\"[data-shortcut-list]\" aria-label=\"Issue and pull request lists\"><h3 class=\"mb-2 font-mono text-xs uppercase tracking-wider text-muted-foreground\">Issue and pull request lists</h3><dl class=\"flex flex-col gap-1.5\"><div class=\"flex items-center justify-between gap-4\"><dt class=\"text-[13px]\">Next item</dt><dd class=\"flex shrink-0 items-center gap-1\"> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">j</kbd></dd></div><div class=\"flex items-center justify-between gap-4\"><dt class=\"text-[13px]\">Previous item</dt><dd class=\"flex shrink-0 items-center gap-1\"> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">k</kbd></dd></div><div class=\"flex items-center justify-between gap-4\"><dt class=\"text-[13px]\">Open the item</dt><dd class=\"flex shrink-0 items-center gap-1\"> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">Enter</kbd></dd></div></dl></section><section data-shortcut-when=\"#file-finder, [data-shortcut-find]\" aria-label=\"Code\"><h3 class=\"mb-2 font-mono text-xs uppercase tracking-wider text-muted-foreground\">Code</h3><dl class=\"flex flex-col gap-1.5\"><div class=\"flex items-center justify-between gap-4\"><dt class=\"text-[13px]\">Find a file</dt><dd class=\"flex shrink-0 items-center gap-1\"> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">t</kbd></dd></div></dl></section><section data-shortcut-when=\"[data-symbol-find]\" aria-label=\"Names in code\"><h3 class=\"mb-2 font-mono text-xs uppercase tracking-wider text-muted-foreground\">Names in code</h3><dl class=\"flex flex-col gap-1.5\"><div class=\"flex items-center justify-between gap-4\"><dt class=\"text-[13px]\">Find symbol</dt><dd class=\"flex shrink-0 items-center gap-1\"> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">s</kbd></dd></div></dl></section><section data-shortcut-when=\"[data-outline-open]:not([hidden])\" aria-label=\"Outline\"><h3 class=\"mb-2 font-mono text-xs uppercase tracking-wider text-muted-foreground\">Outline</h3><dl class=\"flex flex-col gap-1.5\"><div class=\"flex items-center justify-between gap-4\"><dt class=\"text-[13px]\">Open or close the outline</dt><dd class=\"flex shrink-0 items-center gap-1\"> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">o</kbd></dd></div></dl></section><section data-shortcut-when=\"#notifications-view\" aria-label=\"Notifications\"><h3 class=\"mb-2 font-mono text-xs uppercase tracking-wider text-muted-foreground\">Notifications</h3><dl class=\"flex flex-col gap-1.5\"><div class=\"flex items-center justify-between gap-4\"><dt class=\"text-[13px]\">Next notification</dt><dd class=\"flex shrink-0 items-center gap-1\"> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">j</kbd></dd></div><div class=\"flex items-center justify-between gap-4\"><dt class=\"text-[13px]\">Previous notification</dt><dd class=\"flex shrink-0 items-center gap-1\"> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">k</kbd></dd></div><div class=\"flex items-center justify-between gap-4\"><dt class=\"text-[13px]\">Open the thread</dt><dd class=\"flex shrink-0 items-center gap-1\"> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">Enter</kbd></dd></div><div class=\"flex items-center justify-between gap-4\"><dt class=\"text-[13px]\">Select or deselect</dt><dd class=\"flex shrink-0 items-center gap-1\"> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">x</kbd></dd></div><div class=\"flex items-center justify-between gap-4\"><dt class=\"text-[13px]\">Mark as read</dt><dd class=\"flex shrink-0 items-center gap-1\"> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">e</kbd></dd></div><div class=\"flex items-center justify-between gap-4\"><dt class=\"text-[13px]\">Mark as unread</dt><dd class=\"flex shrink-0 items-center gap-1\"> <kbd class=\"font-mono text-[12px] min-w-6 px-1.5 py-0.5 inline-grid place-items-center bg-muted border border-border rounded-sm\">u</kbd></dd></div></dl></section></div><p class=\"px-5 py-3 border-t border-border text-[12px] text-muted-foreground\">Single-key shortcuts don't fire while you type in a field. <a href=\"account_settings.html#keyboard\" class=\"underline underline-offset-2 hover:text-foreground\">Turn them off</a> in your settings.</p></dialog>";
  var GO = { i: 'issues.html', p: 'pulls.html', n: 'notifications.html' };
  var pendingG = 0;
  function mount() {
    if (document.getElementById('shortcuts-dialog')) return;
    var t = document.createElement('template');
    t.innerHTML = DIALOG;
    document.body.append(t.content);
    if (/Mac|iPhone|iPad/.test(navigator.platform)) {
      document.querySelectorAll('#shortcuts-dialog [data-shortcut-mod]').forEach(function (k) { k.textContent = '⌘'; });
    }
  }
  function openHelp() {
    mount();
    var dlg = document.getElementById('shortcuts-dialog');
    dlg.querySelectorAll('[data-shortcut-when]').forEach(function (g) {
      g.hidden = !document.querySelector(g.getAttribute('data-shortcut-when'));
    });
    dlg.showModal();
  }
  document.addEventListener('click', function (e) {
    if (e.target.closest && e.target.closest('[data-shortcuts-open]')) openHelp();
  });
  document.addEventListener('keydown', function (e) {
    var t = e.target;
    if (document.documentElement.dataset.shortcuts === 'off' || e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey || document.querySelector('dialog[open]')) return;
    if (t.isContentEditable || (/^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName) && t.type !== 'checkbox')) return;
    var handled = true;
    if (pendingG && Date.now() - pendingG < 1500) {
      pendingG = 0;
      if (GO[e.key]) location.href = GO[e.key]; else handled = false;
    } else if (e.key === 'g') pendingG = Date.now();
    else if (e.key === '?') openHelp();
    else if (e.key === 't' && document.getElementById('file-finder')) document.getElementById('file-finder').focus();
    else if ((e.key === 'j' || e.key === 'k') && document.querySelector('[data-shortcut-list]') && !document.getElementById('notifications-view')) {
      var links = Array.prototype.map.call(document.querySelector('[data-shortcut-list]').children, function (li) { return li.querySelector('a[href]'); }).filter(Boolean);
      var i = links.indexOf(document.activeElement);
      var n = i < 0 ? (e.key === 'j' ? 0 : links.length - 1) : Math.max(0, Math.min(links.length - 1, i + (e.key === 'j' ? 1 : -1)));
      if (links[n]) links[n].focus(); else handled = false;
    } else handled = false;
    if (handled) e.preventDefault();
  });
})();

// Every page loads this file, so it brings the app's own scripts too.
(function () {
  var s = document.createElement('script');
  s.src = '/assets/select-enhance.js';
  document.head.appendChild(s);
})();

// name-suggest.js is answered by server.js.
(function () {
  var s = document.createElement('script');
  s.src = '/assets/scroll-strip.js';
  document.head.appendChild(s);
  var p = document.createElement('script');
  p.src = '/assets/popover-fit.js';
  document.head.appendChild(p);
  var m = document.createElement('script');
  m.src = '/assets/meta-sep.js';
  document.head.appendChild(m);
  var c = document.createElement('script');
  c.src = '/assets/copy.js';
  document.head.appendChild(c);
  var d = document.createElement('script');
  d.src = '/assets/diff-wrap.js';
  document.head.appendChild(d);
  var n = document.createElement('script');
  n.src = '/assets/name-suggest.js';
  document.head.appendChild(n);
})();

(function () {
  var s = document.createElement('script');
  s.src = 'list-filter.js';
  document.head.appendChild(s);
})();
