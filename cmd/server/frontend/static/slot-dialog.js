(function () {
  if (window.czSlotDialog) return;
  window.czSlotDialog = true;
  document.addEventListener('htmx:after:swap', function () {
    var dialog = document.querySelector('[data-dialog-slot] > dialog:not([data-shown])');
    if (!dialog) return;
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
