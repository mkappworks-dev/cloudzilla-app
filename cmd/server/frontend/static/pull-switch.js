(function () {
  if (window.czPullSwitch) return;
  window.czPullSwitch = true;

  function on(name, run) {
    document.addEventListener(name, function (e) {
      var ctx = e.detail && e.detail.ctx;
      if (ctx && ctx.czSwitch) run(ctx.czSwitch, ctx, e);
    });
  }

  document.addEventListener('htmx:config:request', function (e) {
    var ctx = e.detail.ctx;
    var back = !!ctx.request.headers['HX-History-Restore-Request'];
    if (back) ctx.selectOOB = '#repo-sections';
    if (back || ctx.sourceElement.matches('[data-pull-switch]')) ctx.czSwitch = { link: back ? null : ctx.sourceElement };
  });
  on('htmx:before:request', function (to) { if (to.link) to.link.setAttribute('aria-busy', 'true'); });
  on('htmx:finally:request', function (to) { if (to.link) to.link.removeAttribute('aria-busy'); });
  on('htmx:after:request', function (to, ctx, e) {
    if (ctx.response.status < 400 && !ctx.response.raw.redirected && ctx.text.includes('data-pull-tabs')) return;
    e.preventDefault();
    if (to.link) location.assign(to.link.href); else location.reload();
  });
  on('htmx:after:swap', function (to) {
    var view = to.link && to.link.dataset.pullView && document.getElementById('diff-root');
    if (view) {
      if (view.getBoundingClientRect().top < 0) view.scrollIntoView();
      var next = document.getElementById(to.link.dataset.pullView);
      if (next && next.checkVisibility()) return next.focus({ preventScroll: true });
    } else if (to.link) scrollTo(0, 0);
    document.getElementById('pull-title').focus({ preventScroll: true });
  });
})();
