(function () {
  function part(dialog, name) {
    return dialog.querySelector('[data-settings-import-' + name + ']');
  }

  function show(dialog, name) {
    part(dialog, 'view').replaceChildren(part(dialog, name).content.cloneNode(true));
  }

  function fail(dialog, title, text) {
    show(dialog, 'choose');
    part(dialog, 'body').prepend(part(dialog, 'error').content.cloneNode(true));
    part(dialog, 'error-title').textContent = title;
    part(dialog, 'error-text').textContent = text;
    part(dialog, 'pick').focus();
  }

  function fileInput(dialog) {
    return dialog.querySelector('input[type=file]');
  }

  document.addEventListener('click', function (e) {
    var open = e.target.closest('[data-settings-import-open]');
    if (open) {
      var target = document.getElementById(open.dataset.settingsImportOpen);
      target.querySelector('form').reset();
      show(target, 'choose');
      target.showModal();
      return;
    }
    var dialog = e.target.closest('dialog[data-settings-import]');
    if (!dialog) return;
    if (e.target.closest('[data-settings-import-pick]')) {
      fileInput(dialog).value = '';
      fileInput(dialog).click();
    } else if (e.target.closest('[data-settings-import-back]')) {
      show(dialog, 'choose');
      part(dialog, 'pick').focus();
    } else if (e.target.closest('[data-settings-import-close]')) {
      dialog.close();
    }
  });

  document.addEventListener('change', function (e) {
    if (!e.target.matches('dialog[data-settings-import] input[type=file]')) return;
    var dialog = e.target.closest('dialog');
    var file = e.target.files[0];
    if (file && file.size <= Number(dialog.dataset.maxBytes)) return;
    e.stopPropagation();
    if (file) fail(dialog, file.name + " can't be imported", 'The file is larger than 1 MB. Nothing was changed.');
  }, true);

  document.addEventListener('dragover', function (e) {
    if (e.target.closest('dialog[data-settings-import]')) e.preventDefault();
  });

  document.addEventListener('drop', function (e) {
    var dialog = e.target.closest('dialog[data-settings-import]');
    if (!dialog) return;
    e.preventDefault();
    if (!e.target.closest('[data-settings-import-drop]') || !e.dataTransfer.files.length) return;
    var one = new DataTransfer();
    one.items.add(e.dataTransfer.files[0]);
    fileInput(dialog).files = one.files;
    fileInput(dialog).dispatchEvent(new Event('change', { bubbles: true }));
  });

  ['htmx:error', 'htmx:response:error'].forEach(function (name) {
    document.addEventListener(name, function (e) {
      var ctx = e.detail && e.detail.ctx;
      var dialog = ctx && ctx.sourceElement && ctx.sourceElement.closest('dialog[data-settings-import]');
      if (!dialog) return;
      fail(dialog, 'The request failed', 'If the file changed on disk, choose it again. Reload the page to see the current settings.');
    });
  });
})();
