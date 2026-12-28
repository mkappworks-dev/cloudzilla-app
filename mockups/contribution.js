// Mock-only: ?may=approved, ?may=anon and ?may=banned draw a page for someone the Contributions settings refuse, as
// contribution_notice.templ and contribution_refused.templ do.
(function () {
  var may = new URLSearchParams(location.search).get('may') || 'yes';
  document.querySelectorAll('[data-banned-author]').forEach(function (el) { el.hidden = may !== 'author'; });
  if (may === 'yes' || may === 'author') return;
  var DO = { pulls: 'open pull requests here.', issues: 'open issues here.', discussions: 'start discussions here.', comments: 'comment here.' };
  var LOCK = '<svg class="mt-0.5 shrink-0" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" aria-hidden="true"><rect x="3" y="11" width="18" height="11" rx="2"></rect><path d="M7 11V7a5 5 0 0110 0v4"></path></svg>';
  function words(action) {
    if (may === 'banned') return "You can't contribute to this repository.";
    return 'Only people with write access and approved contributors can ' + DO[action] +
      (may === 'anon' ? ' <a href="login.html" class="underline hover:text-foreground">Sign in</a>' : '');
  }
  document.querySelectorAll('[data-contribute]').forEach(function (el) {
    el.outerHTML = '<p class="flex max-w-[340px] items-start gap-1.5 text-[12px] text-muted-foreground">' + LOCK + '<span>' + words(el.dataset.contribute) + '</span></p>';
  });
  document.querySelectorAll('[data-comment-box]').forEach(function (el) {
    el.outerHTML = '<div class="rounded-md border border-border bg-muted p-4 text-center text-sm text-muted-foreground">' + words('comments') + '</div>';
  });
  document.querySelectorAll('[data-needs-comment], summary[title="Add reaction"]').forEach(function (el) { (el.closest('summary') ? el.parentElement : el).remove(); });
  document.querySelectorAll('[data-review-open]').forEach(function (el) { el.style.display = 'none'; });
  var form = document.querySelector('[data-contribute-form]');
  if (form) {
    var link = form.querySelectorAll('section a')[1], list = link.textContent, href = link.getAttribute('href');
    form.innerHTML = '<section aria-labelledby="refused-title"><p class="font-mono text-xs text-muted-foreground uppercase tracking-wider mb-2">' +
      '<a href="repo.html" class="hover:underline">cloudzilla</a> <span aria-hidden="true">·</span> <a href="' + href + '" class="hover:underline">' + list + '</a></p>' +
      '<h1 id="refused-title" class="text-2xl font-semibold tracking-tight">New ' + list.slice(0, -1).toLowerCase() + '</h1></section>' +
      '<div class="bg-card border border-border rounded-lg p-8 text-center flex flex-col items-center gap-4"><p class="text-foreground font-medium">' + words(form.dataset.contributeForm) + '</p>' +
      '<a href="' + href + '" class="inline-flex items-center justify-center gap-1.5 rounded-md font-medium transition-colors border border-input bg-card hover:bg-accent hover:text-accent-foreground h-8 px-3 text-[13px]">Back to ' + list + '</a></div>';
  }
})();
