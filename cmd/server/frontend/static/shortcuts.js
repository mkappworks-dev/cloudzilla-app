// Site-wide single-key shortcuts and the "?" dialog that lists them. <html data-shortcuts="off"> (the user's setting)
// turns them all off; Ctrl/⌘ chords such as the palette's are not single-key and stay on.
(function () {
  var CHORD_MS = 1500;
  var pendingG = 0;

  function off() {
    return document.documentElement.dataset.shortcuts === 'off';
  }
  window.CzShortcuts = { off: off };

  function typing(t) {
    return t && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName)) && t.type !== 'checkbox' && t.type !== 'radio';
  }

  function openHelp() {
    var dlg = document.getElementById('shortcuts-dialog');
    if (!dlg) return;
    dlg.querySelectorAll('[data-shortcut-when]').forEach(function (g) {
      g.hidden = !document.querySelector(g.getAttribute('data-shortcut-when'));
    });
    dlg.showModal();
  }

  function go(kind) {
    var pal = document.getElementById('command-palette');
    var owner = pal && pal.dataset.owner, repo = pal && pal.dataset.repo;
    if (kind === 'notifications') { location.href = '/notifications'; return; }
    if (owner && repo) location.href = '/' + owner + '/' + repo + '/' + kind;
    else location.href = '/' + kind;
  }

  function moveInList(delta) {
    var list = document.querySelector('[data-shortcut-list]');
    if (!list) return false;
    var links = Array.prototype.map.call(list.children, function (li) { return li.querySelector('a[href]'); }).filter(Boolean);
    if (!links.length) return false;
    // Focus can sit on a row's checkbox or people list, not only on its link.
    var i = links.findIndex(function (a) { return a.closest('[data-shortcut-list] > *').contains(document.activeElement); });
    var next = i < 0 ? (delta > 0 ? 0 : links.length - 1) : Math.max(0, Math.min(links.length - 1, i + delta));
    links[next].focus();
    links[next].scrollIntoView({ block: 'nearest' });
    return true;
  }

  // czBulkSelect counts the ticks through the change event.
  function toggleRow() {
    var li = document.activeElement && document.activeElement.closest('[data-shortcut-list] > li');
    var box = li && li.querySelector('input[name=ids]');
    if (!box) return false;
    box.checked = !box.checked;
    box.dispatchEvent(new Event('change', { bubbles: true }));
    return true;
  }

  function findFile() {
    var finder = document.getElementById('file-finder');
    if (finder) { finder.focus(); return true; }
    var away = document.querySelector('[data-shortcut-find]');
    if (away) { location.href = away.getAttribute('data-shortcut-find'); return true; }
    return false;
  }

  function findSymbol() {
    var button = Array.prototype.find.call(document.querySelectorAll('[data-symbol-find]'), function (b) { return b.offsetParent; });
    if (button) button.click();
    return !!button;
  }

  function toggleOutline() {
    var button = document.querySelector('[data-outline-open]');
    if (button) button.click();
    return !!button;
  }

  document.addEventListener('keydown', function (e) {
    if (off() || e.defaultPrevented || e.isComposing || e.ctrlKey || e.metaKey || e.altKey) return;
    if (typing(e.target) || document.querySelector('dialog[open]')) return;
    var handled = false;
    if (pendingG && Date.now() - pendingG < CHORD_MS) {
      pendingG = 0;
      var to = { i: 'issues', p: 'pulls', n: 'notifications' }[e.key];
      if (to) { go(to); handled = true; }
    } else if (e.key === 'g') {
      pendingG = Date.now();
      handled = true;
    } else if (e.key === '?') {
      openHelp();
      handled = true;
    } else if (e.key === 't') {
      handled = findFile();
    } else if (e.key === 's') {
      handled = findSymbol();
    } else if (e.key === 'o') {
      handled = toggleOutline();
    } else if (e.key === 'x' && !document.getElementById('notifications-view')) {
      handled = toggleRow();
    } else if ((e.key === 'j' || e.key === 'k') && !document.getElementById('notifications-view')) {
      handled = moveInList(e.key === 'j' ? 1 : -1);
    }
    if (handled) e.preventDefault();
  });

  document.addEventListener('click', function (e) {
    if (e.target.closest && e.target.closest('[data-shortcuts-open]')) openHelp();
  });

  function init() {
    if (/Mac|iPhone|iPad/.test(navigator.platform)) {
      document.querySelectorAll('[data-shortcut-mod]').forEach(function (k) { k.textContent = '⌘'; });
    }
    if (!off() && new URLSearchParams(location.search).has('find')) {
      var finder = document.getElementById('file-finder');
      if (finder) finder.focus();
    }
  }
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
  else init();
})();
