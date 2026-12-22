// A MarkdownEditor's saved-reply button loads the viewer's replies into its menu and inserts the chosen one at the
// caret. The list is fetched on every open, so a reply saved in another tab shows up without a reload.
(function () {
  function close(root, refocus) {
    var menu = root.querySelector('[data-saved-replies-menu]');
    var toggle = root.querySelector('[data-saved-replies-toggle]');
    menu.hidden = true;
    menu.innerHTML = '';
    toggle.setAttribute('aria-expanded', 'false');
    if (refocus) toggle.focus();
  }
  function closeAll(except) {
    document.querySelectorAll('[data-saved-replies]').forEach(function (root) {
      if (root !== except && !root.querySelector('[data-saved-replies-menu]').hidden) close(root, false);
    });
  }
  function open(root) {
    var menu = root.querySelector('[data-saved-replies-menu]');
    var toggle = root.querySelector('[data-saved-replies-toggle]');
    toggle.setAttribute('aria-expanded', 'true');
    // The editor cards and the More menu clip an absolute child, so the menu is pinned to the viewport at the toggle's
    // corner and the picker hangs off it.
    var r = toggle.getBoundingClientRect();
    menu.style.cssText = 'position:fixed;z-index:50;width:0;height:0;top:' + r.bottom + 'px;left:' + r.right + 'px';
    menu.hidden = false;
    // The toolbar is a size container, which some browsers make the containing block of a fixed child.
    var at = menu.getBoundingClientRect();
    var top = 2 * r.bottom - at.top;
    menu.style.top = top + 'px';
    menu.style.left = 2 * r.right - at.left + 'px';
    fetch('/api/user/replies', { headers: { 'HX-Request': 'true' }, credentials: 'same-origin' })
      .then(function (res) { if (!res.ok) throw new Error(res.status); return res.text(); })
      .then(function (html) {
        if (menu.hidden) return;
        menu.innerHTML = html;
        var over = menu.firstElementChild.getBoundingClientRect().bottom + 8 - window.innerHeight;
        if (over > 0) menu.style.top = top - over + 'px';
        var first = menu.querySelector('[data-saved-reply-body], a');
        if (first) first.focus();
      })
      .catch(function () {
        if (!menu.hidden) menu.innerHTML = '<p class="absolute z-50 right-0 mt-1 w-72 bg-popover border border-border rounded-md shadow-lg px-3 py-3 text-[13px] text-destructive">Saved replies could not be loaded.</p>';
      });
  }
  function insert(root, body) {
    var ta = root.closest('[data-md-editor]').querySelector('textarea');
    close(root, false);
    if (!ta) return;
    ta.setRangeText(body, ta.selectionStart, ta.selectionEnd, 'end');
    ta.dispatchEvent(new Event('input', { bubbles: true }));
    ta.focus();
  }
  document.addEventListener('click', function (e) {
    var root = e.target.closest && e.target.closest('[data-saved-replies]');
    closeAll(root);
    if (!root) return;
    var reply = e.target.closest('[data-saved-reply-body]');
    if (reply) { insert(root, reply.dataset.savedReplyBody); return; }
    if (e.target.closest('[data-saved-replies-toggle]')) {
      if (root.querySelector('[data-saved-replies-menu]').hidden) open(root); else close(root, true);
    }
  });
  window.addEventListener('scroll', function () { closeAll(null); });
  window.addEventListener('resize', function () { closeAll(null); });
  document.addEventListener('keydown', function (e) {
    var root = e.target.closest && e.target.closest('[data-saved-replies]');
    if (!root || root.querySelector('[data-saved-replies-menu]').hidden) return;
    if (e.key === 'Escape') { e.preventDefault(); close(root, true); return; }
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
    var items = [].slice.call(root.querySelectorAll('[data-saved-reply-body]'));
    if (!items.length) return;
    e.preventDefault();
    var i = items.indexOf(document.activeElement);
    items[(i + (e.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length].focus();
  });
})();
