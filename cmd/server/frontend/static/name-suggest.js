// Completes usernames, and organizations or teams where the field takes them, in every input and textarea with
// data-suggest="<URL answering ?q= with [{name, kind, avatar_url}]>". A textarea holds one name per line.
// Nothing is picked until an arrow key or the pointer does it, so Enter still submits exactly what was typed.
// Its classes come from markdown_editor.templ, select_menu.templ and avatar.templ, so Tailwind generates them; this file
// is not scanned.
(() => {
  const LIST = 'max-h-80 overflow-y-auto rounded-md border border-border bg-popover text-popover-foreground shadow-md p-1 text-sm';
  const OPTION = 'flex items-center gap-2 rounded-sm px-2 py-1.5 cursor-pointer aria-selected:bg-accent aria-selected:text-accent-foreground';
  const AVATAR = 'inline-grid place-items-center shrink-0 bg-muted border border-border font-medium text-muted-foreground h-5 w-5 text-[10px] ';
  const KINDS = { org: 'Organization', team: 'Team' };

  let open = null; // { field, list, names, active }
  let seq = 0;
  let timer;

  const line = field => {
    if (field.tagName !== 'TEXTAREA') return { start: 0, end: field.value.length };
    const at = field.selectionStart;
    const next = field.value.indexOf('\n', at);
    return { start: field.value.lastIndexOf('\n', at - 1) + 1, end: next < 0 ? field.value.length : next };
  };
  const typed = field => {
    const l = line(field);
    return field.value.slice(l.start, l.end).trim().replace(/^@/, '');
  };

  function close() {
    seq++;
    clearTimeout(timer);
    if (!open) return;
    open.list.remove();
    open.field.setAttribute('aria-expanded', 'false');
    open.field.removeAttribute('aria-controls');
    open.field.removeAttribute('aria-activedescendant');
    open = null;
  }

  function place() {
    if (!open) return;
    if (!open.field.isConnected || !open.field.offsetParent) return close();
    const at = open.field.getBoundingClientRect();
    const view = document.documentElement;
    const below = view.clientHeight - at.bottom - 12;
    const above = at.top - 12;
    const list = open.list;
    list.style.maxHeight = '20rem';
    const up = list.offsetHeight > below && above > below;
    Object.assign(list.style, {
      position: 'fixed',
      margin: '0',
      right: 'auto',
      width: Math.min(Math.max(at.width, 256), view.clientWidth - 16) + 'px',
      maxHeight: 'min(20rem, ' + (up ? above : below) + 'px)',
      top: up ? 'auto' : at.bottom + 4 + 'px',
      bottom: up ? view.clientHeight - at.top + 4 + 'px' : 'auto',
    });
    list.style.left = Math.max(8, Math.min(at.left, view.clientWidth - list.offsetWidth - 8)) + 'px';
  }

  function avatar(it) {
    const shape = it.kind === 'user' ? 'rounded-full' : 'rounded-sm';
    if (it.avatar_url) {
      const img = document.createElement('img');
      img.src = it.avatar_url;
      img.alt = '';
      img.className = 'shrink-0 object-cover h-5 w-5 ' + shape;
      return img;
    }
    const s = document.createElement('span');
    s.className = AVATAR + shape;
    s.setAttribute('aria-hidden', 'true');
    s.textContent = it.name.charAt(0).toUpperCase();
    return s;
  }

  function show(field, items) {
    close();
    if (!items.length || (items.length === 1 && items[0].name.toLowerCase() === typed(field).toLowerCase())) return;
    const list = document.createElement('ul');
    list.id = 'name-suggest';
    list.className = LIST;
    list.setAttribute('role', 'listbox');
    list.setAttribute('aria-label', 'Suggestions');
    items.forEach((it, i) => {
      const li = document.createElement('li');
      li.id = 'name-suggest-' + i;
      li.className = OPTION;
      li.setAttribute('role', 'option');
      li.setAttribute('aria-selected', 'false');
      const name = document.createElement('span');
      name.className = 'truncate';
      name.textContent = it.name;
      li.append(avatar(it), name);
      if (KINDS[it.kind]) {
        const kind = document.createElement('span');
        kind.className = 'ml-auto shrink-0 text-xs text-muted-foreground';
        kind.textContent = KINDS[it.kind];
        li.append(kind);
      }
      li.addEventListener('mousemove', () => highlight(i));
      li.addEventListener('click', () => pick(i));
      list.append(li);
    });
    // Keeps the focus in the field, also when the scrollbar is dragged.
    list.addEventListener('mousedown', e => e.preventDefault());
    // A modal dialog makes everything outside it inert, and the popover keeps cards from clipping the list.
    (field.closest('dialog') || document.body).append(list);
    list.popover = 'manual';
    list.showPopover();
    open = { field, list, names: items.map(it => it.name), active: -1 };
    field.setAttribute('aria-expanded', 'true');
    field.setAttribute('aria-controls', list.id);
    place();
  }

  function highlight(i) {
    [...open.list.children].forEach((li, j) => li.setAttribute('aria-selected', String(i === j)));
    if (i !== open.active) open.list.children[i].scrollIntoView({ block: 'nearest' });
    open.active = i;
    open.field.setAttribute('aria-activedescendant', 'name-suggest-' + i);
  }

  function pick(i) {
    const { field, names } = open;
    const l = line(field);
    field.setRangeText(names[i], l.start, l.end, 'end');
    field.dispatchEvent(new Event('input', { bubbles: true }));
    field.dispatchEvent(new Event('change', { bubbles: true }));
    close();
    field.focus();
  }

  const fieldOf = e => (e.target.matches && e.target.matches('[data-suggest]') ? e.target : null);

  document.addEventListener('focusin', e => {
    const field = fieldOf(e);
    if (!field || field.hasAttribute('aria-autocomplete')) return;
    field.setAttribute('role', 'combobox');
    field.setAttribute('aria-autocomplete', 'list');
    field.setAttribute('aria-expanded', 'false');
    field.autocomplete = 'off';
  });

  document.addEventListener('input', e => {
    const field = fieldOf(e);
    if (!field) return;
    const q = typed(field);
    clearTimeout(timer);
    if (q.length < 2) return close();
    const mine = ++seq;
    timer = setTimeout(() => {
      const url = new URL(field.dataset.suggest, location.href);
      url.searchParams.set('q', q);
      fetch(url, { credentials: 'same-origin', headers: { Accept: 'application/json' } })
        .then(r => (r.ok ? r.json() : []))
        .then(items => { if (mine === seq && document.activeElement === field) show(field, items); })
        .catch(() => {});
    }, 150);
  });

  document.addEventListener('keydown', e => {
    if (!open || e.target !== open.field || e.isComposing) return;
    const n = open.names.length;
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      highlight(e.key === 'ArrowDown' ? (open.active + 1) % n : (Math.max(open.active, 0) - 1 + n) % n);
    } else if ((e.key === 'Enter' || e.key === 'Tab') && open.active >= 0 && !e.shiftKey) {
      e.preventDefault();
      pick(open.active);
    } else if (e.key === 'Escape') {
      // Inside a dialog, Esc closes the list and not the dialog.
      e.preventDefault();
      e.stopPropagation();
      close();
    }
  }, true);

  document.addEventListener('focusout', e => { if (fieldOf(e)) close(); });
  document.addEventListener('submit', close, true);
  document.addEventListener('htmx:after:swap', place);
  document.addEventListener('scroll', e => { if (open && e.target !== open.list) place(); }, true);
  window.addEventListener('resize', place);
})();
