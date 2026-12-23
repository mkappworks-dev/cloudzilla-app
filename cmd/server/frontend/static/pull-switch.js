// Moves between a Stack's pull requests, by a [data-pull-switch] link or Back and Forward, without a full load.
(function () {
  if (window.czPullSwitch) return;
  window.czPullSwitch = true;

  function on(name, run) {
    document.addEventListener(name, function (e) {
      var ctx = e.detail && e.detail.ctx;
      if (ctx && ctx.czSwitch) run(ctx.czSwitch, ctx, e);
    });
  }

  // Kept on the request, because after the swap htmx's sourceElement is the new <main> instead of the link.
  document.addEventListener('htmx:config:request', function (e) {
    var ctx = e.detail.ctx;
    // htmx's own history request swaps [hx-history-elt], which is #main-content, and nothing else.
    var back = !!ctx.request.headers['HX-History-Restore-Request'];
    if (back) ctx.selectOOB = '#repo-sections';
    if (back || ctx.sourceElement.matches('[data-pull-switch]')) ctx.czSwitch = { link: back ? null : ctx.sourceElement };
  });
  on('htmx:before:request', function (to) { if (to.link) to.link.setAttribute('aria-busy', 'true'); });
  on('htmx:finally:request', function (to) { if (to.link) to.link.removeAttribute('aria-busy'); });
  // An error, a redirect or another kind of page belongs to a normal load.
  on('htmx:after:request', function (to, ctx, e) {
    if (ctx.response.status < 400 && !ctx.response.raw.redirected && ctx.text.includes('data-pull-tabs')) return;
    e.preventDefault();
    if (to.link) location.assign(to.link.href); else location.reload();
  });
  on('htmx:after:swap', function (to) {
    // On Back and Forward the browser puts the page where the reader left it.
    if (to.link) scrollTo(0, 0);
    document.getElementById('pull-title').focus({ preventScroll: true });
  });
})();
