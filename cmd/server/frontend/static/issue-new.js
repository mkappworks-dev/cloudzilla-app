// The new issue form's template chips load the page again with another template. Once the form was edited, a click on one
// goes through the confirm dialog (data-confirm-action) first.
(function () {
  var form = document.getElementById('issue-new-form');
  if (!form) return;

  function text(name) {
    return form.elements[name].value.replace(/\r\n/g, '\n');
  }
  // The pickers' hidden inputs, as Alpine drew them from the template's presets.
  function choices() {
    return Array.from(new FormData(form))
      .filter(function (f) { return ['title', 'body', 'csrf_token'].indexOf(f[0]) === -1; })
      .map(function (f) { return f.join('='); })
      .sort()
      .join('&');
  }
  var preset = null;
  // Not at load: that waits for images, and a label picked meanwhile would count as preset.
  document.addEventListener('alpine:initialized', function () {
    Alpine.nextTick(function () { preset = choices(); });
  });

  // The text is compared with what the server sent, so a draft that markdown-drafts.js restored counts as an edit. After
  // a failed submit the server sends the typed text back, and data-edited says so.
  function edited() {
    return form.hasAttribute('data-edited') ||
      ['title', 'body'].some(function (name) {
        return text(name) !== form.elements[name].defaultValue.replace(/\r\n/g, '\n');
      }) ||
      (preset !== null && choices() !== preset);
  }

  // Capture on document runs before the confirm dialog's own listener on body.
  document.addEventListener('click', function (e) {
    var chip = e.target.closest('[data-template-chip]');
    if (!chip) return;
    // A new tab leaves this form alone.
    var newTab = e.metaKey || e.ctrlKey || e.shiftKey;
    chip.toggleAttribute('data-confirm-action', !newTab && edited());
  }, true);
})();
