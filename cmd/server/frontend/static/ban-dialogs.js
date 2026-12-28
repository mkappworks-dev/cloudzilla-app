// Asks what to do with the other half before a collaborator is banned, or a banned person is made a collaborator. A form
// names its dialog in data-ban-dialog and, in data-ban-rows, the attribute that marks a row as somebody to ask about.
// It listens on window, ahead of the identity dialog's listener on document, so the question comes before the password.
window.addEventListener('submit', e => {
  const form = e.target;
  const dialog = form.dataset && form.dataset.banDialog && document.getElementById(form.dataset.banDialog);
  if (!dialog) return;
  const lift = form.elements.lift_ban;
  if (e.submitter && dialog.contains(e.submitter)) {
    if (lift) lift.value = e.submitter.dataset.liftBan || '';
    dialog.close();
    return;
  }
  if (lift) lift.value = '';
  dialog.querySelectorAll('input[type=checkbox]').forEach(box => { box.checked = false; });

  const attr = form.dataset.banRows;
  const name = form.elements.username.value.trim().replace(/^@/, '').toLowerCase();
  const row = [...document.querySelectorAll('[' + attr + ']')].find(el => el.getAttribute(attr).toLowerCase() === name);
  if (!row) return;
  e.preventDefault();
  e.stopImmediatePropagation();
  const role = row.dataset.role || '';
  dialog.querySelectorAll('[data-ban-name]').forEach(el => { el.textContent = row.getAttribute(attr); });
  dialog.querySelectorAll('[data-ban-role]').forEach(el => { el.textContent = (role === 'admin' ? 'an ' : 'a ') + role; });
  dialog.showModal();
}, true);
