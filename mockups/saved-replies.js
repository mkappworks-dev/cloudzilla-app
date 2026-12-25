/* Saved-replies menu for every MarkdownEditor mock -- the toolbar button from
   markdown-editor.js or a page's inline toolbar. Mirrors
   cmd/server/frontend/static/saved-replies.js, with SAVED_REPLIES standing in
   for GET /api/v1/user/replies (fragments.SavedRepliesPicker). */
(function () {
  function esc(s) {
    return String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/"/g, '&quot;');
  }
  // The first reply is the one account_settings.html#saved-replies lists.
  var SAVED_REPLIES = [
    ['Thanks for the report', 'Thanks for opening this. I can reproduce it on main and will follow up here once there\'s a fix.'],
    ['Needs reproduction', 'Could you share a minimal reproduction? Steps, expected and actual behaviour help a lot.'],
    ['Duplicate', 'Closing as a duplicate — follow the original issue for updates.']
  ];
  function pickerHTML() {
    var items = SAVED_REPLIES.map(function (r) {
      return '<li><button type="button" class="w-full text-left px-3 py-2 hover:bg-accent focus:bg-accent focus:outline-hidden" data-saved-reply-body="' + esc(r[1]) + '">'
        + '<span class="block text-[13px] font-medium text-foreground truncate">' + esc(r[0]) + '</span>'
        + '<span class="block text-xs text-muted-foreground truncate mt-0.5">' + esc(r[1]) + '</span></button></li>';
    }).join('');
    return '<div class="absolute z-50 right-0 mt-1 w-72 bg-popover text-popover-foreground border border-border rounded-md shadow-lg max-h-64 overflow-y-auto" data-saved-replies-picker>'
      + '<ul class="py-1" aria-label="Saved replies">' + items + '</ul>'
      + '<a href="account_settings.html#saved-replies" class="block border-t border-border px-3 py-2 text-xs text-muted-foreground hover:text-foreground hover:bg-accent">Manage saved replies</a></div>';
  }
  function setPicker(root, open) {
    var menu = root.querySelector('[data-saved-replies-menu]');
    menu.hidden = !open;
    menu.innerHTML = open ? pickerHTML() : '';
    if (open) {
      var r = root.querySelector('[data-saved-replies-toggle]').getBoundingClientRect();
      menu.style.cssText = 'position:fixed;z-index:50;width:0;height:0;top:' + r.bottom + 'px;left:' + r.right + 'px';
      var over = menu.firstElementChild.getBoundingClientRect().bottom + 8 - window.innerHeight;
      if (over > 0) menu.style.top = r.bottom - over + 'px';
    }
    root.querySelector('[data-saved-replies-toggle]').setAttribute('aria-expanded', open ? 'true' : 'false');
  }
  function insert(root, body) {
    var ta = root.closest('[data-md-editor]').querySelector('textarea');
    setPicker(root, false);
    ta.setRangeText(body, ta.selectionStart, ta.selectionEnd, 'end');
    ta.focus();
  }
  document.addEventListener('click', function (e) {
    var root = e.target.closest && e.target.closest('[data-saved-replies]');
    document.querySelectorAll('[data-saved-replies]').forEach(function (r) { if (r !== root) setPicker(r, false); });
    if (!root) return;
    var reply = e.target.closest('[data-saved-reply-body]');
    if (reply) { insert(root, reply.dataset.savedReplyBody); return; }
    if (e.target.closest('[data-saved-replies-toggle]')) {
      var opening = root.querySelector('[data-saved-replies-menu]').hidden;
      setPicker(root, opening);
      if (opening) root.querySelector('[data-saved-reply-body]').focus();
    }
  });
  window.addEventListener('scroll', function () {
    document.querySelectorAll('[data-saved-replies]').forEach(function (r) { setPicker(r, false); });
  });
  document.addEventListener('keydown', function (e) {
    var root = e.target.closest && e.target.closest('[data-saved-replies]');
    if (!root || root.querySelector('[data-saved-replies-menu]').hidden) return;
    if (e.key === 'Escape') { e.preventDefault(); setPicker(root, false); root.querySelector('[data-saved-replies-toggle]').focus(); return; }
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
    var items = [].slice.call(root.querySelectorAll('[data-saved-reply-body]'));
    e.preventDefault();
    var i = items.indexOf(document.activeElement);
    items[(i + (e.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length].focus();
  });
})();
