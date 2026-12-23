// Keeps unsent Markdown editor text across reloads: each editor's textarea is saved under the viewer, its page path (or
// the data-draft-path around it) and its id, restored on the next visit, and cleared once its form submits successfully.
// Keys carry the user id and sign-out drops them all, so a shared browser never shows one account's private draft to
// another.
(function () {
  var PREFIX = 'cz-draft:';
  var palette = document.getElementById('command-palette');
  var user = palette && palette.dataset.userId;
  if (!user) return;
  var SENT = 'cz-draft-sent';
  var MAX_AGE = 14 * 24 * 3600e3;

  function storage() {
    try { return window.localStorage; } catch (e) { return null; }
  }
  // Taken once: a debounced save can run after a swap has moved the address on to another page.
  var keys = new WeakMap();
  function keyOf(ta) {
    if (!keys.has(ta)) {
      var scope = ta.closest('[data-draft-path]');
      keys.set(ta, PREFIX + user + ':' + (scope ? scope.dataset.draftPath : location.pathname) + '#' + ta.id);
    }
    return keys.get(ta);
  }
  function read(key) {
    var st = storage();
    try { return st && JSON.parse(st.getItem(key) || 'null'); } catch (e) { return null; }
  }
  function remove(key) {
    var st = storage();
    try { if (st) st.removeItem(key); } catch (e) {}
  }
  function editorAreas(root) {
    return Array.prototype.filter.call(root.querySelectorAll('[data-md-editor] textarea[id]'), function (ta) {
      return !ta.closest('[data-md-no-draft]');
    });
  }

  // A textarea whose draft couldn't be written (private mode, full storage) is guarded by beforeunload instead. A
  // saved draft needs no prompt: the issue and PR pages reload after many actions, and the text survives those.
  var unsaved = new Set();
  function save(ta) {
    var key = keyOf(ta), st = storage();
    if (ta.value === ta.defaultValue) {
      remove(key);
      unsaved.delete(ta);
      return;
    }
    try {
      // base is the server text the draft started from, so an edit form doesn't resurrect a draft after someone
      // else has changed what it edits.
      st.setItem(key, JSON.stringify({ v: ta.value, base: ta.defaultValue, t: Date.now() }));
      unsaved.delete(ta);
    } catch (e) {
      unsaved.add(ta);
    }
  }

  function note(ta, show) {
    var n = ta.closest('[data-md-editor]').querySelector('[data-md-draft-note]');
    if (n) n.hidden = !show;
  }

  function restore(ta) {
    if (ta.dataset.mdDraft) return;
    ta.dataset.mdDraft = '1';
    var d = read(keyOf(ta));
    if (!d || d.base !== ta.defaultValue || d.v === ta.value) return;
    ta.value = d.v;
    note(ta, true);
    // An editor inside a collapsed form (a line reply, a description edit) would hide the restored text.
    ta.dispatchEvent(new CustomEvent('md-draft-restored', { bubbles: true }));
  }

  var timers = new Map();
  function settle(ta) {
    clearTimeout(timers.get(ta));
    timers.delete(ta);
  }
  function clearForm(form) {
    editorAreas(form).forEach(function (ta) {
      settle(ta);
      remove(keyOf(ta));
      unsaved.delete(ta);
      note(ta, false);
    });
  }

  document.addEventListener('input', function (e) {
    var ta = e.target;
    if (ta.tagName !== 'TEXTAREA' || !ta.id || !ta.closest('[data-md-editor]') || ta.closest('[data-md-no-draft]')) return;
    settle(ta);
    timers.set(ta, setTimeout(function () { timers.delete(ta); save(ta); }, 300));
  });
  window.addEventListener('pagehide', function () {
    Array.from(timers.keys()).forEach(function (ta) { settle(ta); save(ta); });
  });

  document.addEventListener('click', function (e) {
    var btn = e.target.closest('[data-md-draft-discard]');
    if (!btn) return;
    var ta = btn.closest('[data-md-editor]').querySelector('textarea');
    ta.value = ta.defaultValue;
    remove(keyOf(ta));
    note(ta, false);
    ta.focus();
  });

  // htmx forms: a request from the form itself (not the Preview tab inside it) that succeeded. A form error comes back
  // as a 200 with HX-Retarget, so that keeps the draft.
  document.addEventListener('htmx:after:request', function (e) {
    // Not e.target: htmx reports a form that a swap has removed on the document.
    var ctx = e.detail && e.detail.ctx, elt = ctx && ctx.sourceElement;
    if (!ctx || !ctx.response || ctx.response.status >= 400 || (ctx.hx && ctx.hx.retarget)) return;
    var form = elt.tagName === 'FORM' ? elt : (elt.type === 'submit' && elt.form);
    if (form) clearForm(form);
  });

  // Plain forms navigate away, so the draft is cleared on the next page, and only if that page isn't the form's own
  // (a validation error re-renders the form where it was).
  document.addEventListener('submit', function (e) {
    var form = e.target;
    if (form.matches('[data-palette-signout]')) { dropAll(); return; }
    if (e.defaultPrevented || ['hx-post', 'hx-put', 'hx-patch'].some(function (a) { return form.hasAttribute(a); })) return;
    var keys = editorAreas(form).map(keyOf);
    if (!keys.length) return;
    try { sessionStorage.setItem(SENT, JSON.stringify({ from: location.pathname, keys: keys })); } catch (err) {}
  });

  function settleSent() {
    var sent;
    try { sent = JSON.parse(sessionStorage.getItem(SENT) || 'null'); sessionStorage.removeItem(SENT); } catch (e) { return; }
    if (sent && sent.from !== location.pathname) sent.keys.forEach(remove);
  }

  function dropAll() {
    var st = storage();
    try {
      for (var i = st.length - 1; i >= 0; i--) {
        if (st.key(i).indexOf(PREFIX) === 0) st.removeItem(st.key(i));
      }
    } catch (e) {}
  }

  function prune() {
    var st = storage();
    if (!st) return;
    try {
      for (var i = st.length - 1; i >= 0; i--) {
        var k = st.key(i);
        if (k && k.indexOf(PREFIX) === 0) {
          var d = read(k);
          if (!d || Date.now() - d.t > MAX_AGE) st.removeItem(k);
        }
      }
    } catch (e) {}
  }

  window.addEventListener('beforeunload', function (e) {
    var dirty = Array.from(unsaved).some(function (ta) { return ta.isConnected && ta.value !== ta.defaultValue; });
    if (dirty) e.preventDefault();
  });

  function run() { editorAreas(document).forEach(restore); }
  document.addEventListener('DOMContentLoaded', function () { settleSent(); prune(); run(); });
  document.addEventListener('htmx:after:swap', run);
})();
