// The avatar stack (AvatarStack in avatar.templ): one person shows a handle, more open a list of names.
// Pages built by script call czAvatarStack; static rows carry data-avatar-stack="Reviewer" data-names="yuki,ada".
(function () {
  function avatar(name) {
    return '<span class="inline-grid place-items-center shrink-0 rounded-full bg-muted border border-border font-medium text-muted-foreground h-6 w-6 text-xs" aria-hidden="true">' + name.slice(0, 1).toUpperCase() + '</span>';
  }
  window.czAccountChip = function (name) {
    return '<a href="profile.html" class="inline-flex max-w-full items-center gap-1.5 rounded-sm text-xs text-foreground hover:underline focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring">' + avatar(name) + '<span class="truncate">' + name + '</span></a>';
  };
  window.czAvatarStack = function (names, noun, showNoun) {
    if (!names.length) return '';
    if (names.length === 1) {
      return '<span class="inline-flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground"><span class="' + (showNoun ? '' : 'sr-only') + '">' + noun + '</span>' + avatar(names[0]) + '<span class="truncate">' + names[0] + '</span></span>';
    }
    return '<details class="relative z-10 min-w-0 text-xs text-muted-foreground"><summary class="flex w-fit cursor-pointer list-none items-center gap-1.5 rounded-md hover:text-foreground focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring [&::-webkit-details-marker]:hidden"><span class="' + (showNoun ? '' : 'sr-only') + '">' + noun + 's<span class="sr-only">: ' + names.join(', ') + '</span></span>' +
      '<span class="inline-flex shrink-0 items-center -space-x-1.5" aria-hidden="true">' +
      names.slice(0, 2).map(function (n) { return '<span class="rounded-full ring-2 ring-card">' + avatar(n) + '</span>'; }).join('') +
      (names.length > 2 ? '<span class="inline-grid place-items-center h-6 min-w-6 px-1 rounded-full bg-muted border border-border ring-2 ring-card text-xs font-medium text-muted-foreground">+' + (names.length - 2) + '</span>' : '') +
      '</span><svg class="shrink-0" width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><path d="M7 10l5 5 5-5"></path></svg></summary><ul class="mt-2 space-y-1.5">' +
      names.map(function (n) { return '<li>' + czAccountChip(n) + '</li>'; }).join('') + '</ul></details>';
  };
  document.querySelectorAll('[data-avatar-stack]').forEach(function (el) {
    el.outerHTML = czAvatarStack(el.dataset.names.split(','), el.dataset.avatarStack, el.dataset.noun !== 'hidden');
  });
})();
