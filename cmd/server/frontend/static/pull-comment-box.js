// The Add comment box beside a pull request's tabs. popdown.js opens it and markdown-drafts.js keeps its text; this
// labels the button and says what became of a post.
(function () {
  if (window.czPullCommentBox) return;
  window.czPullCommentBox = true;

  function el(id) { return document.getElementById(id); }

  function label() {
    var form = el('pr-comment-form');
    if (!form) return;
    var button = document.querySelector('[data-popdown-open="comment-panel"]');
    var draft = !!el('pr-comment-body').value.trim();
    if (!form.querySelector('[type="submit"][aria-busy]')) form.querySelector('[type="submit"]').disabled = !draft;
    form.querySelector('[data-comment-hint]').textContent = draft ? 'Draft saved' : 'Markdown supported · drop or attach images';
    var waiting = draft && !el('comment-panel').open;
    button.querySelector('[data-comment-label]').textContent = waiting ? 'Finish comment' : 'Add comment';
    button.querySelector('[data-comment-draft]').hidden = !waiting;
  }

  function added(form) {
    form.reset();
    el('comment-panel').close();
    label();
    if (el('conversations')) return;
    document.querySelectorAll('[data-conversation-count]').forEach(function (n) {
      n.textContent = Number(n.textContent) + 1;
      n.hidden = false;
    });
    var activity = el('pull-activity');
    if (activity) {
      htmx.ajax('GET', location.pathname, {
        target: activity, select: '#pull-activity', selectOOB: '#look-comments', swap: 'outerHTML', czActivity: activity,
      });
    }
  }

  function ownForm(e) {
    var form = e.detail && e.detail.ctx && e.detail.ctx.sourceElement;
    return form && form.id === 'pr-comment-form' && form.isConnected ? form : null;
  }

  // Not captured, so that markdown-drafts.js, which clears the draft, reads the same form.
  document.addEventListener('htmx:after:request', function (e) {
    var form = ownForm(e);
    if (form && e.detail.ctx.response.status < 400) added(form);
  });
  // The refresh of Activity also swaps by id, which would reach the next pull request once the Stack was switched.
  document.addEventListener('htmx:before:swap', function (e) {
    var activity = e.detail.ctx.czActivity;
    if (activity && !activity.isConnected) e.preventDefault();
  });

  document.addEventListener('input', function (e) {
    if (e.target.id === 'pr-comment-body') label();
  });
  document.addEventListener('keydown', function (e) {
    if (e.target.id !== 'pr-comment-body' || e.key !== 'Enter' || !(e.metaKey || e.ctrlKey)) return;
    e.preventDefault();
    // requestSubmit() would also send through a button that is disabled because the comment is already on its way.
    var submit = e.target.form.querySelector('[type="submit"]');
    if (!e.repeat && !submit.disabled) e.target.form.requestSubmit(submit);
  });
  // "Discard it" empties the field without an input event.
  document.addEventListener('click', function (e) { if (e.target.closest('#comment-panel')) setTimeout(label); });
  ['popdown:open', 'popdown:close', 'md-draft-restored', 'htmx:after:swap', 'htmx:finally:request', 'DOMContentLoaded'].forEach(function (name) {
    document.addEventListener(name, label);
  });
  label();
})();
