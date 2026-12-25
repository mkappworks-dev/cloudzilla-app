(function () {
  var state = new URLSearchParams(location.search).get('author');
  if (state !== 'outside' && state !== 'offered' && state !== 'claimed') return;
  var claimed = state === 'claimed';
  var tag = function (text) {
    return ' <span class="rounded-full border border-border px-1.5 text-xs font-normal text-muted-foreground wrap-anywhere">' + text + '</span>';
  };
  document.querySelectorAll('[data-imported-author]').forEach(function (el) {
    var cls = el.dataset.importedAuthor;
    var holder = document.createElement('template');
    holder.innerHTML = !claimed
      ? '<span class="' + cls + '">octo-bob</span>' + tag('imported from github.com') +
        (state === 'outside' ? ' ' : ' <a href="account_settings.html#imported" class="whitespace-nowrap text-xs font-normal text-foreground underline underline-offset-2">This may be you</a> ')
      : '<a href="profile.html" class="' + cls + ' hover:underline">malith</a>' + tag('imported from github.com · octo-bob') + ' ';
    el.replaceWith(holder.content);
  });
  var name = claimed ? 'malith' : 'octo-bob (github.com)';
  document.querySelectorAll('[data-imported-name]').forEach(function (el) { el.textContent = name; });
  document.querySelectorAll('[data-imported-initial]').forEach(function (el) {
    el.textContent = claimed ? 'M' : 'O';
    if (el.hasAttribute('aria-label')) el.setAttribute('aria-label', name);
  });
  if (!claimed) document.querySelectorAll('[data-imported-person]').forEach(function (el) {
    el.removeAttribute('href');
    el.classList.remove('hover:underline');
  });
})();
