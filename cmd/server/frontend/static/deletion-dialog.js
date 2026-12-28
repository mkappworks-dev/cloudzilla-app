(function () {
  if (window.czDeletionDialog) return;
  window.czDeletionDialog = true;
  document.addEventListener('htmx:after:swap', function () {
    var slot = document.getElementById('deletion-slot');
    var dialog = slot && slot.querySelector('dialog');
    if (!dialog || dialog.dataset.shown) return;
    dialog.dataset.shown = 'true';
    dialog.addEventListener('close', function (e) { if (e.target === dialog) dialog.remove(); });
    dialog.showModal();
  });
  document.addEventListener('click', function (e) {
    var cancel = e.target.closest('[data-deletion-cancel]');
    if (cancel) cancel.closest('dialog').close();
  });
})();
