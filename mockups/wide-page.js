(function () {
  var asked = new URLSearchParams(location.search).get('wide');
  var wide = asked !== null ? asked === '1' : /(?:^|; )cz_wide=1/.test(document.cookie);
  var css = document.createElement('style');
  css.textContent = '@media (min-width: 1500px) { html[data-wide-page] .max-w-\\[1400px\\] { max-width: none } }';
  document.head.appendChild(css);
  function apply() {
    var on = wide && /\/blob(\.html)?$/.test(location.pathname);
    document.documentElement.toggleAttribute('data-wide-page', on);
    document.querySelectorAll('[data-wide-toggle]').forEach(function (b) { b.setAttribute('aria-pressed', String(on)); });
  }
  document.addEventListener('click', function (e) {
    if (!e.target.closest('[data-wide-toggle]')) return;
    wide = !wide;
    document.cookie = 'cz_wide=' + (wide ? 1 : 0) + '; path=/; SameSite=Lax';
    apply();
  });
  window.czWide = apply;
  apply();
})();
