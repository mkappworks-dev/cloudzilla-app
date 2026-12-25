// Mock only: ?author=offered|claimed shows a page whose author wrote it before the repository was imported, as
// components.Author does. The nodes to change are marked data-imported-author, with the classes the name keeps.
(function () {
  var state = new URLSearchParams(location.search).get('author');
  if (state !== 'offered' && state !== 'claimed') return;
  var tag = function (text) {
    return ' <span class="rounded-full border border-border px-1.5 text-xs font-normal text-muted-foreground wrap-anywhere">' + text + '</span>';
  };
  document.querySelectorAll('[data-imported-author]').forEach(function (el) {
    var cls = el.dataset.importedAuthor;
    var holder = document.createElement('template');
    holder.innerHTML = state === 'offered'
      ? '<span class="' + cls + '">octo-bob</span>' + tag('imported from github.com') +
        ' <a href="account_settings.html#imported" class="whitespace-nowrap text-xs font-normal text-foreground underline underline-offset-2">This may be you</a> '
      : '<a href="profile.html" class="' + cls + ' hover:underline">malith</a>' + tag('imported from github.com · octo-bob') + ' ';
    el.replaceWith(holder.content);
  });
  document.querySelectorAll('[data-imported-initial]').forEach(function (el) { el.textContent = state === 'offered' ? 'O' : 'M'; });
})();
