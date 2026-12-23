(function () {
  var comment = document.querySelector('[data-comment-open]');
  function button(cls) {
    return '<button type="button" data-review-open class="' + cls + ' inline-flex shrink-0 items-center justify-center gap-1.5 rounded-md font-medium transition-colors bg-primary text-primary-foreground hover:bg-primary/90 focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring text-[13px]">' +
      '<span><span data-review-label>Review</span><span data-review-rest class="sm:max-lg:sr-only"> changes</span></span>' +
      '<span data-review-count hidden class="inline-grid place-items-center h-[18px] min-w-[18px] px-1 rounded-full bg-current/15 font-mono text-xs">0</span>' +
      '<svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" aria-hidden="true"><path d="M7 10l5 5 5-5"></path></svg></button>';
  }
  comment.insertAdjacentHTML('afterend', button('max-sm:hidden h-9 px-3'));
  // The phone's tab row has no space left, so its button joins Edit and Code beside the title.
  document.getElementById('pull-title').parentElement.lastElementChild.insertAdjacentHTML(
    document.getElementById('edit-pr-btn') ? 'beforeend' : 'afterend', button('sm:hidden h-8 px-3'));

  window.czPullReview = {
    set: function (on, pending) {
      document.querySelectorAll('[data-review-open]').forEach(function (b) { b.hidden = !on; });
      ['bg-primary', 'text-primary-foreground', 'hover:bg-primary/90'].forEach(function (c) { comment.classList.toggle(c, !on); });
      ['border', 'border-input', 'bg-card', 'hover:bg-accent'].forEach(function (c) { comment.classList.toggle(c, on); });
      document.querySelectorAll('[data-review-label]').forEach(function (el) { el.textContent = pending ? 'Finish' : 'Review'; });
      document.querySelectorAll('[data-review-rest]').forEach(function (el) { el.textContent = pending ? ' review' : ' changes'; });
      document.querySelectorAll('[data-review-count]').forEach(function (el) { el.textContent = pending; el.hidden = !pending; });
    },
  };
  czPullReview.set(true, 0);

  if (document.getElementById('review-dialog')) return;
  var number = document.querySelector('#pull-title [aria-label]').textContent;
  function verdict(value, name, note) {
    return '<label class="flex items-start gap-3 cursor-pointer"><input type="radio" name="state" value="' + value + '"' + (value === 'commented' ? ' checked' : '') + ' class="h-4 w-4 shrink-0 mt-0.5" />' +
      '<span class="text-sm"><span class="font-medium block">' + name + '</span><span class="text-muted-foreground text-[12px]">' + note + '</span></span></label>';
  }
  document.body.insertAdjacentHTML('beforeend',
    '<dialog id="review-dialog" aria-labelledby="review-dialog-title" class="w-[30rem]"><div class="sticky top-0 z-10 bg-card flex flex-col gap-1 px-4 py-3 border-b border-border">' +
    '<h2 id="review-dialog-title" class="text-base font-semibold leading-tight">Review changes</h2><p class="text-[13px] text-muted-foreground leading-snug">Add a summary and choose a verdict for <strong class="text-foreground">' + number + '</strong>.</p></div>' +
    '<form id="review-form" novalidate><div class="p-4 text-sm">' + CZMarkdownEditor.html({ compact: true, rows: 4, id: 'review-body', placeholder: 'Leave a summary — Markdown supported', attrs: 'aria-describedby="review-body-hint"' }) +
    '<p id="review-body-hint" class="mt-1.5 text-[12px] text-muted-foreground"></p><div role="radiogroup" aria-label="Review type" class="grid gap-3 mt-4">' +
    verdict('commented', 'Comment', 'General feedback, without approving or blocking.') + verdict('approved', 'Approve', 'Counts toward the required approvals for main.') +
    verdict('changes_requested', 'Request changes', 'Blocks merging until you approve or your review is dismissed.') + '</div></div></form>' +
    '<div class="sticky bottom-0 z-10 bg-card flex flex-wrap items-center justify-end gap-2 px-4 py-3 max-lg:pb-[calc(0.75rem+env(safe-area-inset-bottom))] border-t border-border">' +
    '<button type="button" data-popdown-close class="inline-flex items-center justify-center rounded-md text-sm font-medium transition-colors border border-input bg-card hover:bg-accent hover:text-accent-foreground h-9 px-4">Cancel</button>' +
    '<button type="submit" form="review-form" class="inline-flex items-center justify-center rounded-md font-medium transition-colors bg-primary text-primary-foreground hover:bg-primary/90 h-9 px-4 text-sm">Submit review</button></div></dialog>');
  var panel = document.getElementById('review-dialog'), form = document.getElementById('review-form');
  var body = document.getElementById('review-body'), hint = document.getElementById('review-body-hint');
  var RULE = { commented: 'A Comment review needs a summary.', changes_requested: 'Request changes needs a summary of what to fix.', approved: '' };
  var FIX = { commented: 'Add a summary to submit a Comment review.', changes_requested: 'Add a summary of what to fix to request changes.' };
  function refresh(rejected) {
    hint.textContent = (rejected ? FIX : RULE)[form.elements.state.value];
    hint.classList.toggle('text-destructive', rejected);
    hint.classList.toggle('text-muted-foreground', !rejected);
    body.toggleAttribute('aria-invalid', rejected);
  }
  form.addEventListener('input', function () { refresh(false); });
  form.addEventListener('submit', function (e) {
    e.preventDefault();
    if (form.elements.state.value !== 'approved' && !body.value.trim()) { refresh(true); body.focus(); return; }
    form.reset();
    refresh(false);
    panel.close();
    czToast('Review submitted');
  });
  refresh(false);
  czPopdown(panel, '[data-review-open]', { open: function () { body.focus({ preventScroll: true }); }, close: function () {} });
})();
