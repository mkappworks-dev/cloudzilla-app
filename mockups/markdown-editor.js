/* MarkdownEditor -- shared write/preview editor for the mockups.
   Mirrors the live Templ component (internal/view/components/markdown_editor.templ).

   Standalone use -- the mount's <textarea> supplies the initial value:
     <div data-markdown-editor data-rows="18" data-placeholder="Edit the description…">
       <textarea>existing markdown…</textarea>
     </div>
     <script src="markdown-editor.js"></script>

   Add data-standalone="false" when the mount already sits inside a bordered
   card (the editor then drops its own border, e.g. the gist file card).

   Composed use -- other components call CZMarkdownEditor.html({ ... }) to embed
   the editor markup in their own template (see comment-editor.js).

   Auto-hydrates every [data-markdown-editor] mount on load. Markup below is a
   fixed build-time template; the only inputs are data-* attributes / opts. */
(function () {
  var TOOLBAR = [
    ['bold', 'Bold', '<path d="M6 4h8a4 4 0 014 4 4 4 0 01-4 4H6zM6 12h9a4 4 0 014 4 4 4 0 01-4 4H6z"/>'],
    ['italic', 'Italic', '<line x1="19" y1="4" x2="10" y2="4"/><line x1="14" y1="20" x2="5" y2="20"/><line x1="15" y1="4" x2="9" y2="20"/>'],
    ['code', 'Code', '<polyline points="16 18 22 12 16 6"/><polyline points="8 6 2 12 8 18"/>'],
    ['link', 'Insert link', '<path d="M10 13a5 5 0 007.07 0l3-3a5 5 0 00-7.07-7.07l-1 1"/><path d="M14 11a5 5 0 00-7.07 0l-3 3a5 5 0 007.07 7.07l1-1"/>'],
    ['quote', 'Quote', '<path d="M3 21c3 0 7-1 7-8V5c0-1.25-.76-2.02-2-2H4c-1.25 0-2 .75-2 1.97V11c0 1.25.75 2 2 2 1 0 1 0 1 1v1c0 1-1 2-2 2s-1 .01-1 1.03V20c0 1 0 1 1 1z"/><path d="M15 21c3 0 7-1 7-8V5c0-1.25-.76-2.02-2-2h-4c-1.25 0-2 .75-2 1.97V11c0 1.25.75 2 2 2h.75c0 2.25.25 4-2.75 4v3c0 1 0 1 1 1z"/>'],
    ['list', 'Bulleted list', '<line x1="9" y1="6" x2="20" y2="6"/><line x1="9" y1="12" x2="20" y2="12"/><line x1="9" y1="18" x2="20" y2="18"/><circle cx="4.5" cy="6" r="1"/><circle cx="4.5" cy="12" r="1"/><circle cx="4.5" cy="18" r="1"/>'],
    ['task', 'Task list', '<rect x="3" y="5" width="6" height="6" rx="1"/><path d="M3 17l2 2 4-4"/><line x1="13" y1="8" x2="21" y2="8"/><line x1="13" y1="17" x2="21" y2="17"/>']
  ];
  function toolbar(compact) {
    return TOOLBAR.map(function (b) {
      return '<button type="button" data-md-action="' + b[0] + '" aria-label="' + b[1] + '" title="' + b[1] + '" class="shrink-0 grid place-items-center rounded-sm hover:bg-accent hover:text-foreground ' + (compact ? 'h-6 w-6' : 'h-7 w-7') + '">'
        + '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false">' + b[2] + '</svg></button>';
      }).join('') + `
      <div class="relative" data-saved-replies>
        <button type="button" data-saved-replies-toggle aria-label="Insert a saved reply" title="Insert a saved reply" aria-haspopup="true" aria-expanded="false" class="shrink-0 grid place-items-center rounded-sm hover:bg-accent hover:text-foreground ${compact ? 'h-6 w-6' : 'h-7 w-7'}">
          <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><polyline points="9 14 4 9 9 4"/><path d="M20 20v-7a4 4 0 00-4-4H4"/></svg>
        </button>
        <div data-saved-replies-menu hidden></div>
      </div>`;
  }

  function esc(s) {
    return String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;');
  }

  var editorSeq = 0;

  /* Returns the MarkdownEditor markup as a string.
     opts: { rows, placeholder, value, standalone, compact, id, attrs }
     compact mirrors MarkdownEditorCompact: line comments and dialogs. */
  function html(opts) {
    var uid = 'md' + (++editorSeq);
    opts = opts || {};
    var c = !!opts.compact;
    var rows = parseInt(opts.rows, 10) || 5;
    var paneHeight = (c ? rows * 20 + 16 : rows * 22 + 24) + 'px';
    var placeholder = opts.placeholder || 'Leave a comment — Markdown supported';
    var shell = c ? 'md-editor relative rounded-sm border border-input bg-background font-sans has-[textarea[aria-invalid=true]]:border-destructive'
      : opts.standalone ? 'md-editor relative border border-border rounded-md bg-card overflow-hidden' : 'md-editor relative';
    var tab = c ? 'px-2 py-1.5 text-xs border-b-2 -mb-px' : 'px-3 py-2 text-[13px] border-b-2 -mb-px';
    return `
      <div class="${shell}" data-md-editor>
        <div class="js-only flex items-center gap-2 border-b border-border ${c ? 'px-1.5' : 'px-3'}">
          <div role="tablist" aria-label="Editor mode" class="flex">
            <button type="button" role="tab" id="${uid}-tab-write" aria-controls="${uid}-pane-write" tabindex="0" data-md-tab="write" aria-selected="true" class="${tab} border-foreground text-foreground font-medium">Write</button>
            <button type="button" role="tab" id="${uid}-tab-preview" aria-controls="${uid}-pane-preview" tabindex="-1" data-md-tab="preview" aria-selected="false" class="${tab} border-transparent text-muted-foreground hover:text-foreground">Preview</button>
          </div>
          <div data-scroll-strip class="ml-auto min-w-0 flex items-center gap-0.5 text-muted-foreground overflow-x-auto [scrollbar-width:none] [&>*]:shrink-0" aria-label="Formatting">${toolbar(c)}</div>
        </div>
        <div id="${uid}-pane-write" role="tabpanel" aria-labelledby="${uid}-tab-write" data-md-pane="write">
          <textarea ${opts.id ? 'id="' + opts.id + '"' : ''} name="body" rows="${rows}" placeholder="${placeholder}" aria-label="Markdown editor" ${opts.attrs || ''} class="w-full font-mono leading-relaxed bg-transparent resize-none focus:outline-hidden placeholder:text-muted-foreground ${c ? 'px-2.5 py-2 text-xs' : 'px-3 py-3 text-[13px]'}" style="height:${paneHeight}">${esc(opts.value || '')}</textarea>
        </div>
        <div id="${uid}-pane-preview" role="tabpanel" aria-labelledby="${uid}-tab-preview" tabindex="0" data-md-pane="preview" class="hidden ${c ? 'px-2.5 py-2' : 'px-4 py-3'} prose" style="height:${paneHeight};overflow-y:auto">
          <p class="text-muted-foreground text-[13px]">Nothing to preview.</p>
        </div>
      </div>`;
  }

  /* Replaces a [data-markdown-editor] mount with the rendered editor. */
  function hydrate(mount) {
    var ta = mount.querySelector('textarea');
    mount.outerHTML = html({
      rows: mount.getAttribute('data-rows'),
      placeholder: mount.getAttribute('data-placeholder') || '',
      value: ta ? ta.value : '',
      standalone: mount.getAttribute('data-standalone') !== 'false',
      compact: mount.hasAttribute('data-compact'),
      id: mount.getAttribute('data-id') || '',
      attrs: mount.getAttribute('data-attrs') || ''
    });
  }

  /* write/preview tabs + formatting toolbar -- delegated, so it covers every
     [data-md-editor] on the page, including ones rendered by comment-editor.js. */
  function setMode(ed, mode) {
    ed.querySelectorAll('[data-md-tab]').forEach(function (t) {
      var on = t.dataset.mdTab === mode;
      t.classList.toggle('border-foreground', on);
      t.classList.toggle('text-foreground', on);
      t.classList.toggle('font-medium', on);
      t.classList.toggle('border-transparent', !on);
      t.classList.toggle('text-muted-foreground', !on);
      t.setAttribute('aria-selected', on ? 'true' : 'false');
      t.tabIndex = on ? 0 : -1;
    });
    ed.querySelector('[data-md-pane="write"]').classList.toggle('hidden', mode !== 'write');
    ed.querySelector('[data-md-pane="preview"]').classList.toggle('hidden', mode !== 'preview');
  }
  var linePrefix = { quote: '> ', list: '- ', task: '- [ ] ' };
  function wrap(ta, action) {
    if (linePrefix[action]) {
      var ls = ta.value.lastIndexOf('\n', ta.selectionStart - 1) + 1, le = ta.selectionEnd;
      ta.setRangeText(ta.value.slice(ls, le).split('\n').map(function (l) { return linePrefix[action] + l; }).join('\n'), ls, le, 'end');
      ta.focus();
      return;
    }
    var s = ta.selectionStart, e = ta.selectionEnd, sel = ta.value.slice(s, e);
    var pairs = { bold: ['**', '**'], italic: ['_', '_'], code: ['`', '`'] };
    var out = action === 'link' ? '[' + (sel || 'text') + '](url)'
      : (pairs[action] || ['', ''])[0] + (sel || 'text') + (pairs[action] || ['', ''])[1];
    ta.setRangeText(out, s, e, 'end');
    ta.focus();
  }
  document.addEventListener('keydown', function (e) {
    var tab = e.target.closest && e.target.closest('[data-md-tab]');
    if (!tab || e.altKey || e.ctrlKey || e.metaKey) return;
    var tabs = [].slice.call(tab.closest('[role=tablist]').querySelectorAll('[role=tab]'));
    var i = tabs.indexOf(tab);
    var next = { ArrowRight: i + 1, ArrowLeft: i - 1, Home: 0, End: tabs.length - 1 }[e.key];
    if (next === undefined) return;
    e.preventDefault();
    var to = tabs[(next + tabs.length) % tabs.length];
    to.focus();
    to.click();
  });
  document.addEventListener('click', function (e) {
    var tab = e.target.closest('[data-md-tab]');
    if (tab) { setMode(tab.closest('[data-md-editor]'), tab.dataset.mdTab); return; }
    var act = e.target.closest('[data-md-action]');
    if (act) {
      var ta = act.closest('[data-md-editor]').querySelector('textarea');
      if (ta) wrap(ta, act.dataset.mdAction);
    }
  });

  document.querySelectorAll('[data-markdown-editor]').forEach(hydrate);
  window.CZMarkdownEditor = { html: html };
})();
