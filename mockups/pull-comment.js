/* The "Add comment" button beside a pull request's tabs and the panel it opens, the same on all five tabs. `pr.html` sets
   czPullComment.post to draw a comment itself; the other pages keep it for `pr.html` to draw when it opens. */
(function () {
  var POSTED = 'cz-mock-pull-comments', DRAFT = 'cz-mock-pull-comment-draft-', VIEW = 'cz-mock-pull-comment-view';
  var RING = 'focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring ';
  var nav = document.querySelector('nav[aria-label="Pull request views"]');
  var pull = '';

  nav.parentElement.insertAdjacentHTML('afterend',
    '<button type="button" data-comment-open class="relative inline-flex shrink-0 items-center justify-center gap-2 rounded-md bg-primary text-primary-foreground h-9 px-3 text-[13px] font-medium hover:bg-primary/90 ' + RING + 'max-xl:size-9 max-xl:p-0">' +
    '<svg class="shrink-0" width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 15a2 2 0 01-2 2H7l-4 4V5a2 2 0 012-2h14a2 2 0 012 2z"></path><path d="M12 7v6M9 10h6"></path></svg>' +
    '<span data-comment-label class="max-xl:sr-only">Add comment</span>' +
    '<span data-comment-draft hidden class="absolute -right-1 -top-1 size-2.5 rounded-full border-2 border-background bg-primary xl:hidden" aria-hidden="true"></span></button>');
  // The editor's own frame and underlined tabs would be a box in a box here, so the panel restyles both.
  var EDITOR = '[&_.md-editor]:rounded-none [&_.md-editor]:border-0 [&_.md-editor]:bg-transparent [&_[role=tablist]]:gap-1 [&_[role=tablist]]:py-1.5 ' +
    '[&_[data-md-tab]]:mb-0 [&_[data-md-tab]]:rounded-md [&_[data-md-tab]]:border-0 [&_[data-md-tab]]:px-2.5 [&_[data-md-tab]]:py-1 [&_[data-md-tab][aria-selected=true]]:bg-accent [&_textarea]:px-4 [&_[data-md-pane=preview]]:px-4 ';
  document.body.insertAdjacentHTML('beforeend',
    '<dialog id="comment-panel" aria-labelledby="comment-panel-title" class="w-[32rem]">' +
    '<form id="comment-form" novalidate class="' + EDITOR + '">' +
    '<header class="flex items-center gap-3 py-3 pl-4 pr-2.5"><span data-me class="inline-grid size-8 shrink-0 place-items-center rounded-full border border-border bg-muted text-xs font-medium text-muted-foreground" aria-hidden="true">M</span>' +
    '<div class="min-w-0 flex-1"><h2 id="comment-panel-title" class="text-sm font-medium leading-tight">Add a comment</h2><p class="mt-0.5 text-xs text-muted-foreground">Appears in Conversation on <span class="font-mono" data-comment-pull></span></p></div>' +
    '<button type="button" data-popdown-close class="grid size-9 max-lg:size-10 shrink-0 place-items-center self-start rounded-md text-muted-foreground hover:bg-accent hover:text-foreground ' + RING + '" aria-label="Close and keep the draft" title="Close and keep the draft"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M18 6L6 18M6 6l12 12"></path></svg></button></header>' +
    '<div class="border-y border-border">' + CZMarkdownEditor.html({ rows: 6, id: 'pr-comment-body', placeholder: 'Write a comment…', standalone: true }) + '</div>' +
    '<div class="flex items-center gap-3 py-3 pl-4 pr-3 max-lg:pb-[calc(0.75rem+env(safe-area-inset-bottom))]"><p data-comment-hint class="min-w-0 flex-1 text-xs text-muted-foreground"></p>' +
    '<button type="submit" class="inline-flex h-9 items-center gap-2 rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground hover:bg-primary/90 disabled:bg-muted disabled:text-muted-foreground ' + RING + '">Comment</button></div></form></dialog>');

  var panel = document.getElementById('comment-panel');
  var form = document.getElementById('comment-form');
  var input = document.getElementById('pr-comment-body');
  var button = document.querySelector('[data-comment-open]');

  function posted() { return JSON.parse(sessionStorage.getItem(POSTED)) || []; }
  function label() {
    var draft = !!input.value.trim();
    form.querySelector('[type=submit]').disabled = !draft;
    form.querySelector('[data-comment-hint]').textContent = draft ? 'Draft saved' : 'Markdown supported · drop or attach images';
    draft = draft && !panel.open;
    button.querySelector('[data-comment-label]').textContent = draft ? 'Finish comment' : 'Add comment';
    button.querySelector('[data-comment-draft]').hidden = !draft;
  }
  function save() {
    if (input.value.trim()) sessionStorage.setItem(DRAFT + pull, input.value); else sessionStorage.removeItem(DRAFT + pull);
    label();
  }
  function use(n) {
    if (String(n) === pull) return;
    if (pull) save();
    pull = String(n);
    input.value = sessionStorage.getItem(DRAFT + pull) || '';
    panel.querySelector('[data-comment-pull]').textContent = '#' + pull;
    label();
  }
  function said(href, id) {
    var t = document.createElement('div');
    t.setAttribute('role', 'status');
    t.className = 'fixed bottom-4 right-4 z-[100] flex items-center gap-3 rounded-md border border-border bg-popover px-3 py-2 text-sm text-popover-foreground shadow-md';
    t.innerHTML = 'Comment added <a href="' + href + '"' + (id ? ' data-open="' + id + '"' : '') + ' class="font-medium underline underline-offset-2">View</a>';
    t.querySelector('a').addEventListener('click', function () {
      if (!id) sessionStorage.setItem(VIEW, '1');
      setTimeout(function () { t.remove(); });
    });
    document.body.append(t);
    setTimeout(function () { t.remove(); }, 8000);
  }

  document.addEventListener('click', function (e) {
    if (e.target.closest('#comment-panel [data-md-tab=preview]')) {
      var preview = panel.querySelector('[data-md-pane=preview]');
      preview.classList.add('whitespace-pre-wrap');
      preview.textContent = input.value || 'Nothing to preview.';
    }
  });
  panel.addEventListener('keydown', function (e) {
    if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) form.requestSubmit();
  });
  input.addEventListener('input', save);
  // The toolbar and saved replies change the text without an input event.
  panel.addEventListener('click', function () { setTimeout(save); });
  form.addEventListener('submit', function (e) {
    e.preventDefault();
    var text = input.value.trim();
    if (!text) { input.focus(); return; }
    sessionStorage.setItem(POSTED, JSON.stringify(posted().concat({ pull: pull, text: text })));
    input.value = '';
    save();
    panel.close();
    if (window.czPullComment.post) { window.czPullComment.post(text); return; }
    count(1);
    said('pr.html#tab=conversation');
  });
  function count(n) {
    var el = nav.querySelector('a[href="pr.html#tab=conversation"] .font-mono');
    if (el) el.textContent = Number(el.textContent) + n;
  }
  document.querySelectorAll('[data-mock-reset]').forEach(function (b) {
    b.addEventListener('click', function () {
      sessionStorage.removeItem(POSTED);
      input.value = '';
      save();
    }, true);
  });

  czPopdown(panel, '[data-comment-open]', {
    open: function () {
      panel.querySelector('[data-md-tab=write]').click();
      input.focus({ preventScroll: true });
      label();
    },
    close: save,
  });
  use('341');
  count(posted().filter(function (c) { return c.pull === pull; }).length);
  window.czPullComment = {
    use: use, posted: posted, said: said,
    takeView: function () { var on = sessionStorage.getItem(VIEW); sessionStorage.removeItem(VIEW); return !!on; },
  };
})();
