// czCopy(text, source) copies text and resolves to whether it did, so a control only says "Copied" when that is true.
// source is the element showing the text, if the page has one. When the browser refuses, the source is selected and an
// error toast says so; a text with no source goes into the toast, selected there.
(function () {
  // Plain HTTP has no navigator.clipboard, and self-hosted servers are often reached that way.
  function legacyCopy(text, host) {
    var active = document.activeElement;
    var ta = document.createElement('textarea');
    ta.value = text;
    ta.readOnly = true;
    ta.style.cssText = 'position:fixed;top:0;left:0;opacity:0';
    host.appendChild(ta);
    ta.select();
    var ok = false;
    try { ok = document.execCommand('copy'); } catch (e) { /* refused, like a false return */ }
    ta.remove();
    if (active && active.focus) active.focus({ preventScroll: true });
    return ok;
  }

  function select(el) {
    if (typeof el.select === 'function') {
      el.focus({ preventScroll: true });
      el.select();
      return;
    }
    var range = document.createRange();
    range.selectNodeContents(el);
    var sel = getSelection();
    sel.removeAllRanges();
    sel.addRange(range);
  }

  function toast(detail) {
    detail.type = 'error';
    document.dispatchEvent(new CustomEvent('toast', { detail: detail }));
  }

  function refused(text, source) {
    if (source) {
      select(source);
      toast({ message: 'Copy failed. Text selected, copy it by hand.' });
      return;
    }
    toast({ message: 'Copy failed. Text selected, copy it by hand:', text: text, duration: 0 });
    var shown = document.querySelectorAll('[data-toast-text]');
    if (shown.length) select(shown[shown.length - 1]);
  }

  window.czCopy = function (text, source) {
    // A modal dialog makes everything outside it inert, a textarea on the body included.
    var host = (source || document.activeElement || document.body).closest('dialog') || document.body;
    var write = navigator.clipboard ? navigator.clipboard.writeText(text) : Promise.reject();
    return write.then(function () { return true; }, function () {
      if (legacyCopy(text, host)) return true;
      refused(text, source);
      return false;
    });
  };
})();
