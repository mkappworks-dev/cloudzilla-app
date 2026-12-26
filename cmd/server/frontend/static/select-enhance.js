// Draws every select[data-select-menu] (components.Select) as the popover listbox SelectMenu uses. The native select
// stays in the form, hidden, and stays the source of truth: forms submit it, htmx and onchange see its change event,
// x-model writes reach the trigger through the patched value setter, and field-validation.js still checks it.
// Its classes come from select_menu.templ, so Tailwind generates them; this file is not scanned.
(() => {
  const LIST = 'absolute top-full mt-1.5 z-50 w-max min-w-full max-h-80 overflow-y-auto rounded-md border border-border bg-popover text-popover-foreground shadow-md p-1 text-sm focus:outline-hidden';
  const OPTION = 'flex items-center gap-2 rounded-sm px-2 py-1.5 cursor-default select-none';
  const OPTION_OFF = 'flex items-center gap-2 rounded-sm px-2 py-1.5 cursor-not-allowed select-none text-muted-foreground';
  const ACTIVE = ['bg-accent', 'text-accent-foreground'];
  const GROUP = 'px-2 py-1 text-xs text-muted-foreground';
  const CHECK = '<svg class="ml-auto shrink-0" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><path d="M20 6L9 17l-5-5"></path></svg>';
  const valueDesc = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value');
  const indexDesc = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'selectedIndex');
  let uid = 0;

  function enhance(select) {
    if (select.dataset.selectEnhanced || select.multiple) return;
    select.dataset.selectEnhanced = 'true';
    const wrap = select.parentElement;
    wrap.classList.add('relative');
    const id = select.id || 'select-' + ++uid;
    const btnID = id + '-trigger';

    const btn = document.createElement('button');
    btn.type = 'button';
    btn.id = btnID;
    btn.className = select.className + ' items-center text-left';
    btn.setAttribute('aria-haspopup', 'listbox');
    btn.setAttribute('aria-expanded', 'false');
    const current = document.createElement('span');
    current.className = 'truncate';
    btn.appendChild(current);

    const list = document.createElement('ul');
    list.className = LIST;
    list.setAttribute('role', 'listbox');
    list.tabIndex = -1;
    list.hidden = true;
    list.id = id + '-listbox';

    current.id = id + '-value';
    // The trigger is named "<label> <current value>", so its visible text is part of its name; the label's clicks
    // move to the trigger, which is what a keyboard or screen reader reaches.
    let labelID = '';
    document.querySelectorAll('label[for="' + CSS.escape(id) + '"]').forEach(l => {
      if (!l.id) l.id = id + '-label';
      l.htmlFor = btnID;
      labelID = l.id;
    });
    if (!labelID && select.getAttribute('aria-label')) {
      const name = document.createElement('span');
      name.id = id + '-name';
      name.hidden = true;
      name.textContent = select.getAttribute('aria-label');
      btn.appendChild(name);
      labelID = name.id;
    }
    if (labelID) {
      btn.setAttribute('aria-labelledby', labelID + ' ' + current.id);
      list.setAttribute('aria-labelledby', labelID);
    }
    for (const a of ['aria-describedby', 'aria-invalid']) {
      if (select.hasAttribute(a)) btn.setAttribute(a, select.getAttribute(a));
    }

    select.classList.add('sr-only');
    select.tabIndex = -1;
    select.setAttribute('aria-hidden', 'true');
    select.after(btn, list);

    let active = -1;
    let typed = '';
    let typedAt = 0;
    const opts = () => [...list.querySelectorAll('[role=option]')];
    const enabled = li => li && li.getAttribute('aria-disabled') !== 'true';

    function render() {
      list.replaceChildren();
      let n = 0;
      const add = (o, into) => {
        const li = document.createElement('li');
        li.id = id + '-opt-' + n++;
        li.setAttribute('role', 'option');
        li.dataset.index = String(o.index);
        li.setAttribute('aria-selected', String(o.selected));
        li.className = o.disabled ? OPTION_OFF : OPTION;
        if (o.disabled) li.setAttribute('aria-disabled', 'true');
        const text = document.createElement('span');
        text.className = 'truncate';
        text.textContent = o.textContent.trim();
        li.appendChild(text);
        li.insertAdjacentHTML('beforeend', CHECK);
        if (!o.selected) li.lastElementChild.classList.add('invisible');
        into.appendChild(li);
      };
      for (const child of select.children) {
        if (child.tagName === 'OPTGROUP') {
          const g = document.createElement('li');
          g.setAttribute('role', 'presentation');
          g.className = GROUP;
          g.textContent = child.label;
          list.appendChild(g);
          for (const o of child.children) if (o.tagName === 'OPTION' && !o.hidden) add(o, list);
        } else if (child.tagName === 'OPTION' && !child.hidden) {
          add(child, list);
        }
      }
    }
    function sync() {
      const o = select.options[indexDesc.get.call(select)];
      current.textContent = o ? o.textContent.trim() : '';
      btn.disabled = select.disabled;
      if (!list.hidden) render();
    }
    function setActive(i) {
      const all = opts();
      all.forEach((li, j) => ACTIVE.forEach(c => li.classList.toggle(c, j === i)));
      active = i;
      if (all[i]) {
        list.setAttribute('aria-activedescendant', all[i].id);
        all[i].scrollIntoView({ block: 'nearest' });
      }
    }
    function step(from, delta) {
      const all = opts();
      for (let k = 1; k <= all.length; k++) {
        const i = (from + delta * k + all.length * k) % all.length;
        if (enabled(all[i])) return i;
      }
      return from;
    }
    function outside(e) {
      if (!wrap.contains(e.target)) hide(false);
    }
    // A dialog scrolls itself, so a list past its footer would be cut off.
    function openUpInDialog() {
      const dialog = wrap.closest('dialog');
      if (!dialog) return;
      const top = el => el.getBoundingClientRect().top;
      list.classList.remove('bottom-full', 'mb-1.5');
      list.classList.add('top-full', 'mt-1.5');
      const box = list.getBoundingClientRect();
      const floor = dialog.lastElementChild ? top(dialog.lastElementChild) : dialog.getBoundingClientRect().bottom;
      if (box.bottom <= floor || top(wrap) - box.height < top(dialog)) return;
      list.classList.remove('top-full', 'mt-1.5');
      list.classList.add('bottom-full', 'mb-1.5');
    }
    function show() {
      if (select.disabled) return;
      render();
      list.hidden = false;
      document.addEventListener('click', outside);
      list.style.left = '0';
      list.style.right = 'auto';
      if (list.getBoundingClientRect().right > document.documentElement.clientWidth - 8) {
        list.style.left = 'auto';
        list.style.right = '0';
      }
      openUpInDialog();
      btn.setAttribute('aria-expanded', 'true');
      const all = opts();
      const sel = all.findIndex(li => li.getAttribute('aria-selected') === 'true');
      setActive(sel >= 0 ? sel : step(-1, 1));
      list.focus();
    }
    function hide(refocus) {
      list.hidden = true;
      document.removeEventListener('click', outside);
      btn.setAttribute('aria-expanded', 'false');
      if (refocus) btn.focus();
    }
    function choose(i) {
      const li = opts()[i];
      if (!enabled(li)) return;
      hide(true);
      const index = Number(li.dataset.index);
      if (index === indexDesc.get.call(select)) return;
      indexDesc.set.call(select, index);
      sync();
      select.dispatchEvent(new Event('input', { bubbles: true }));
      select.dispatchEvent(new Event('change', { bubbles: true }));
    }

    btn.addEventListener('click', () => (list.hidden ? show() : hide(false)));
    btn.addEventListener('keydown', e => {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        show();
      }
    });
    list.addEventListener('mousemove', e => {
      const li = e.target.closest('[role=option]');
      if (li && enabled(li)) setActive(opts().indexOf(li));
    });
    list.addEventListener('click', e => {
      const li = e.target.closest('[role=option]');
      if (li) choose(opts().indexOf(li));
    });
    list.addEventListener('keydown', e => {
      switch (e.key) {
        case 'ArrowDown': e.preventDefault(); setActive(step(active, 1)); break;
        case 'ArrowUp': e.preventDefault(); setActive(step(active, -1)); break;
        case 'Home': e.preventDefault(); setActive(step(-1, 1)); break;
        case 'End': e.preventDefault(); setActive(step(0, -1)); break;
        case 'Enter':
        case ' ': e.preventDefault(); choose(active); break;
        case 'Escape': e.preventDefault(); e.stopPropagation(); hide(true); break;
        case 'Tab': hide(false); break;
        default:
          if (e.key.length === 1 && !e.metaKey && !e.ctrlKey && !e.altKey) {
            const now = Date.now();
            typed = (now - typedAt > 500 ? '' : typed) + e.key.toLowerCase();
            typedAt = now;
            const i = opts().findIndex(li => enabled(li) && li.textContent.trim().toLowerCase().startsWith(typed));
            if (i >= 0) setActive(i);
          }
      }
    });

    // Scripts (Alpine x-model, form resets) set the value without an event.
    Object.defineProperty(select, 'value', {
      configurable: true,
      get() { return valueDesc.get.call(this); },
      set(v) { valueDesc.set.call(this, v); sync(); },
    });
    Object.defineProperty(select, 'selectedIndex', {
      configurable: true,
      get() { return indexDesc.get.call(this); },
      set(v) { indexDesc.set.call(this, v); sync(); },
    });
    select.addEventListener('change', sync);
    // field-validation.js focuses the first invalid control; send that to the trigger.
    select.addEventListener('focus', () => btn.focus());
    select.form?.addEventListener('reset', () => setTimeout(sync, 0));
    new MutationObserver(sync).observe(select, { childList: true, subtree: true, attributes: true, characterData: true });
    new MutationObserver(() => {
      for (const a of ['aria-describedby', 'aria-invalid']) {
        if (select.hasAttribute(a)) btn.setAttribute(a, select.getAttribute(a));
        else btn.removeAttribute(a);
      }
    }).observe(select, { attributes: true, attributeFilter: ['aria-describedby', 'aria-invalid'] });
    sync();
  }

  const run = root => (root.querySelectorAll ? root : document).querySelectorAll('select[data-select-menu]').forEach(enhance);
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', () => run(document));
  else run(document);
  document.addEventListener('htmx:after:swap', () => run(document));
  new MutationObserver(records => {
    for (const r of records) for (const n of r.addedNodes) {
      if (n.nodeType !== 1) continue;
      if (n.matches('select[data-select-menu]')) enhance(n);
      else run(n);
    }
  }).observe(document.documentElement, { childList: true, subtree: true });
})();
