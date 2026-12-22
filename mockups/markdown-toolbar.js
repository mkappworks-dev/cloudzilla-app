/* The formatting tools of components.MarkdownEditor, for markdown-editor.js and the pages that draw an editor inline
   (an empty <div data-md-toolbar></div> in its bar). Load it after shell.js and before the scripts that wire the tools.
   The app's static/markdown-toolbar.js places the More menu here too. */
(function () {
  // [action, label, the toolbar width it needs ('' for any), icon]
  var TOOLS = [
    ['bold', 'Bold', '', '<path d="M6 4h8a4 4 0 014 4 4 4 0 01-4 4H6zM6 12h9a4 4 0 014 4 4 4 0 01-4 4H6z"/>'],
    ['italic', 'Italic', '', '<line x1="19" y1="4" x2="10" y2="4"/><line x1="14" y1="20" x2="5" y2="20"/><line x1="15" y1="4" x2="9" y2="20"/>'],
    ['code', 'Code', 'medium', '<polyline points="16 18 22 12 16 6"/><polyline points="8 6 2 12 8 18"/>'],
    ['link', 'Insert link', 'medium', '<path d="M10 13a5 5 0 007.07 0l3-3a5 5 0 00-7.07-7.07l-1 1"/><path d="M14 11a5 5 0 00-7.07 0l-3 3a5 5 0 007.07 7.07l1-1"/>'],
    ['quote', 'Quote', 'wide', '<path d="M3 21c3 0 7-1 7-8V5c0-1.25-.76-2.02-2-2H4c-1.25 0-2 .75-2 1.97V11c0 1.25.75 2 2 2 1 0 1 0 1 1v1c0 1-1 2-2 2s-1 .01-1 1.03V20c0 1 0 1 1 1z"/><path d="M15 21c3 0 7-1 7-8V5c0-1.25-.76-2.02-2-2h-4c-1.25 0-2 .75-2 1.97V11c0 1.25.75 2 2 2h.75c0 2.25.25 4-2.75 4v3c0 1 0 1 1 1z"/>'],
    ['list', 'Bulleted list', 'wide', '<line x1="9" y1="6" x2="20" y2="6"/><line x1="9" y1="12" x2="20" y2="12"/><line x1="9" y1="18" x2="20" y2="18"/><circle cx="4.5" cy="6" r="1"/><circle cx="4.5" cy="12" r="1"/><circle cx="4.5" cy="18" r="1"/>'],
    ['task', 'Task list', 'wide', '<rect x="3" y="5" width="6" height="6" rx="1"/><path d="M3 17l2 2 4-4"/><line x1="13" y1="8" x2="21" y2="8"/><line x1="13" y1="17" x2="21" y2="17"/>']
  ];
  var ICONS = {
    attach: '<path d="M21.4 11.6l-8.5 8.5a5.5 5.5 0 01-7.8-7.8l8.5-8.5a3.7 3.7 0 015.2 5.2l-8.5 8.5a1.8 1.8 0 01-2.6-2.6l7.8-7.8"/>',
    reply: '<polyline points="9 14 4 9 9 4"/><path d="M20 20v-7a4 4 0 00-4-4H4"/>',
    more: '<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>'
  };
  var ITEM = 'flex w-full items-center gap-2.5 rounded-sm px-2 py-1.5 text-left hover:bg-accent hover:text-accent-foreground touch:py-2.5 [&_svg]:text-muted-foreground';
  var SHOW = { '': 'grid', medium: 'hidden @min-[19.7rem]/md-bar:grid', wide: 'hidden @md/md-bar:grid' };
  var seq = 0;
  function icon(paths) {
    return '<svg width="13" height="13" class="shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false">' + paths + '</svg>';
  }
  function html(compact) {
    var id = 'md-more-' + (++seq);
    var btn = 'shrink-0 place-items-center rounded-sm hover:bg-accent hover:text-foreground ' + (compact ? 'h-6 w-6' : 'h-7 w-7');
    return '<div class="ml-auto flex items-center gap-0.5 text-muted-foreground" role="group" aria-label="Formatting" data-md-toolbar>'
      + TOOLS.map(function (t) {
        return '<button type="button" data-md-action="' + t[0] + '" aria-label="' + t[1] + '" title="' + t[1] + '" class="' + btn + ' ' + SHOW[t[2]] + '">' + icon(t[3]) + '</button>';
      }).join('')
      + '<button type="button" data-md-attach aria-label="Attach images" title="Attach images" class="' + btn + ' hidden in-data-attachments-url:grid">' + icon(ICONS.attach) + '</button>'
      + '<div class="relative hidden @md/md-bar:block" data-saved-replies><button type="button" data-saved-replies-toggle aria-label="Insert a saved reply" title="Insert a saved reply" aria-haspopup="true" aria-expanded="false" class="' + btn + ' grid">' + icon(ICONS.reply) + '</button><div data-saved-replies-menu hidden></div></div>'
      + '<button type="button" popovertarget="' + id + '" aria-label="More formatting" title="More formatting" class="' + btn + ' grid @md/md-bar:hidden">' + icon(ICONS.more) + '</button>'
      + '<div id="' + id + '" popover data-md-more role="group" aria-label="More formatting" class="fixed inset-auto m-0 w-52 rounded-md border border-border bg-popover text-popover-foreground shadow-lg p-1 text-[13px]">'
      + TOOLS.filter(function (t) { return t[2]; }).map(function (t) {
        return '<button type="button" data-md-action="' + t[0] + '" class="' + ITEM + (t[2] === 'medium' ? ' @min-[19.7rem]/md-bar:hidden' : '') + '">' + icon(t[3]) + t[1] + '</button>';
      }).join('')
      + '<div class="relative" data-saved-replies><button type="button" data-saved-replies-toggle aria-haspopup="true" aria-expanded="false" class="' + ITEM + '">' + icon(ICONS.reply) + 'Insert a saved reply</button><div data-saved-replies-menu hidden></div></div>'
      + '</div></div>';
  }
  function fill(root) {
    root.querySelectorAll('[data-md-toolbar]').forEach(function (el) { el.outerHTML = html(false); });
  }
  window.CZMarkdownToolbar = html;
  window.CZMarkdownToolbar.fill = fill;
  fill(document);

  document.addEventListener('click', function (e) {
    if (!e.target.closest('[data-md-attach]')) return;
    var ta = e.target.closest('[data-md-editor]').querySelector('textarea');
    var input = document.createElement('input');
    input.type = 'file';
    input.multiple = true;
    input.accept = 'image/png,image/jpeg,image/gif,image/webp';
    input.addEventListener('change', function () {
      ta.closest('[data-md-editor]').querySelector('[data-md-tab="write"]').click();
      [].forEach.call(input.files, function (f) {
        ta.setRangeText('![' + f.name + '](/attachments/sample.png)\n', ta.selectionStart, ta.selectionEnd, 'end');
      });
      ta.focus();
    });
    input.click();
  });

  var s = document.createElement('script');
  s.src = '/assets/markdown-toolbar.js';
  document.head.appendChild(s);
})();
