// The server renders the choice from the cookie (internal/handler/file_tree_handler.go).
document.addEventListener('click', function (e) {
  var button = e.target.closest('[data-wide-toggle]');
  if (!button) return;
  var wide = document.documentElement.toggleAttribute('data-wide-page');
  button.setAttribute('aria-pressed', String(wide));
  document.cookie = 'cz_wide=' + (wide ? 1 : 0) + '; path=/; SameSite=Lax';
});
