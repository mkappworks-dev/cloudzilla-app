(function () {
  if (window.czDeletionDialog) return;
  window.czDeletionDialog = true;
  document.addEventListener('htmx:after:swap', function () {
    var slot = document.getElementById('deletion-slot');
    var dialog = slot && slot.querySelector('dialog');
    if (!dialog || dialog.dataset.shown) return;
    dialog.dataset.shown = 'true';
    dialog.addEventListener('close', function (e) { 
      if (e.target !== dialog) return;
      if (dialog.querySelector('[data-reload-on-close]')) location.reload();
      dialog.remove();
    });
    dialog.showModal();
    // A list that scrolls would take the focus otherwise.
    var first = dialog.querySelector('[data-first-focus], input:not([type=hidden]), textarea');
    if (first) first.focus({ preventScroll: true });
  });
  document.addEventListener('click', function (e) {
    var cancel = e.target.closest('[data-deletion-cancel]');
    if (cancel) cancel.closest('dialog').close();
  });
})();
