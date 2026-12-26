/* Row menus, dialogs, filters and admin mode of admin_repositories.html and admin_organizations.html.
 * Mock only: nothing is saved. ?admin_mode=1 draws the pages in admin mode, ?dialog=<id> opens that dialog for the
 * first row that has it, and the filter form works on the sample rows. */
(function () {
  var q = new URLSearchParams(location.search), mode = q.get('admin_mode') === '1';
  var rows = Array.from(document.querySelectorAll('tr[data-row]'));
  function is(row, word) { return row.dataset.row.split(' ').includes(word); }

  var text = (q.get('q') || '').toLowerCase(), state = q.get('state') || '', visibility = q.get('visibility') || '', shown = 0;
  ['q', 'state', 'visibility', 'owners'].forEach(function (name) {
    var field = document.querySelector('main form [name=' + name + ']');
    if (field && q.has(name)) field.value = q.get(name);
  });
  rows.forEach(function (row) {
    row.hidden = !row.querySelector('td').firstElementChild.textContent.toLowerCase().includes(text) ||
      (state ? !is(row, state) : is(row, 'deleted')) || (visibility && !is(row, visibility)) || (q.get('owners') === 'none' && !is(row, 'noowner'));
    if (!row.hidden) shown++;
  });
  document.querySelector('[data-empty]').hidden = shown > 0;
  document.querySelector('table').hidden = !shown;
  var count = document.querySelector('h1').nextElementSibling;
  count.textContent = count.textContent.replace(/^\d+/, shown).replace(/^1 repositories/, '1 repository').replace(/^1 organizations/, '1 organization');

  if (mode) {
    document.getElementById('cz-header').setAttribute('data-admin-mode', '');
    var keep = document.createElement('input');
    keep.type = 'hidden'; keep.name = 'admin_mode'; keep.value = '1';
    document.querySelector('main form[method=GET]').prepend(keep);
  } else {
    rows.forEach(function (row) {
      if (is(row, 'owned') || is(row, 'deleted')) return;
      var name = row.querySelector('td a');
      if (is(row, 'private')) name.replaceWith(Object.assign(document.createElement('span'), { className: 'font-medium text-foreground wrap-anywhere', textContent: name.textContent }));
      var menu = row.querySelector('[data-row-menu]'), owner = menu.querySelector('[data-admin-dialog=admin-org-owner]');
      if (!owner) { menu.remove(); return; }
      menu.querySelectorAll('[role=menu] > *').forEach(function (item) { if (item !== owner) item.remove(); });
    });
    document.querySelector('[data-needs-mode]').hidden = !rows.some(function (row) { return !row.hidden && !is(row, 'owned') && !is(row, 'deleted'); });
  }

  function closeMenus(but) {
    document.querySelectorAll('[data-row-menu]').forEach(function (m) {
      if (m === but) return;
      m.querySelector('[role=menu]').hidden = true;
      m.querySelector('button').setAttribute('aria-expanded', 'false');
    });
  }
  function open(button) {
    var d = document.getElementById(button.dataset.adminDialog), v = JSON.parse(button.dataset.fill);
    var copy = d.querySelector('template').content.cloneNode(true);
    copy.querySelectorAll('[data-fill-text]').forEach(function (el) { el.textContent = v[el.dataset.fillText]; });
    var name = copy.querySelector('[name=confirm_name]');
    if (name) {
      name.pattern = v.pattern;
      name.addEventListener('input', function () {
        var wrong = name.value.trim() !== '' && name.value !== v.name;
        document.getElementById(name.id + '-mismatch').hidden = !wrong;
        if (wrong) name.setAttribute('aria-invalid', 'true'); else name.removeAttribute('aria-invalid');
      });
    }
    document.getElementById(d.id + '-body').replaceChildren(copy);
    d.showModal();
  }
  document.addEventListener('click', function (e) {
    var menu = e.target.closest('[data-row-menu]'), close = e.target.closest('dialog [data-dialog-close]'), opener = e.target.closest('[data-admin-dialog]');
    closeMenus(opener ? null : menu);
    if (close) close.closest('dialog').close();
    if (opener) { open(opener); return; }
    if (menu && e.target.closest('button') === menu.querySelector('button')) {
      var panel = menu.querySelector('[role=menu]');
      panel.hidden = !panel.hidden;
      menu.querySelector('button').setAttribute('aria-expanded', String(!panel.hidden));
    }
  });
  document.addEventListener('keydown', function (e) { if (e.key === 'Escape') closeMenus(); });
  // Runs only after field-validation.js and identity-dialog.js let the submit through.
  document.addEventListener('submit', function (e) {
    var d = e.target.closest('dialog[id^=admin-]');
    if (!d) return;
    e.preventDefault();
    d.close();
  });

  var first = q.get('dialog') && document.querySelector('tr[data-row]:not([hidden]) [data-admin-dialog="' + CSS.escape(q.get('dialog')) + '"]');
  if (first) open(first);
})();
