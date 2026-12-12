// Suggests people and the repository org's teams after @, and issues or pull requests after # in a Markdown editor,
// from the palette's search (GET /search/palette?format=json), which already filters by what the viewer may read. The
// textarea follows the ARIA combobox pattern while the list is open: focus stays in it and aria-activedescendant names
// the active row.
(function () {
  // One slash is allowed so `@acme/co` keeps suggesting teams.
  var TOKEN = /(^|[\s(\[])([@#])([\w.\-]*(?:\/[\w.\-]*)?)$/;
  var palette = document.getElementById('command-palette');
  if (!palette) return;
  var owner = palette.dataset.owner || '', repo = palette.dataset.repo || '';

  var state = null; // { ta, list, start, items, active, seq }
  var seq = 0, timer;

  function close() {
    if (!state) return;
    state.list.hidden = true;
    state.list.textContent = '';
    state.ta.setAttribute('aria-expanded', 'false');
    state.ta.removeAttribute('aria-activedescendant');
    state = null;
  }

  function wire(ta, list) {
    if (ta.getAttribute('role') === 'combobox') return;
    ta.setAttribute('role', 'combobox');
    ta.setAttribute('aria-autocomplete', 'list');
    ta.setAttribute('aria-controls', list.id);
    ta.setAttribute('aria-expanded', 'false');
  }

  // Copies the textarea's text box into an off-screen div to find where the caret sits.
  function caretPoint(ta) {
    var cs = getComputedStyle(ta), div = document.createElement('div');
    ['boxSizing', 'width', 'paddingTop', 'paddingRight', 'paddingBottom', 'paddingLeft', 'borderTopWidth',
      'borderLeftWidth', 'fontFamily', 'fontSize', 'fontWeight', 'lineHeight', 'letterSpacing', 'tabSize']
      .forEach(function (p) { div.style[p] = cs[p]; });
    div.style.position = 'absolute';
    div.style.visibility = 'hidden';
    div.style.whiteSpace = 'pre-wrap';
    div.style.overflowWrap = 'break-word';
    div.textContent = ta.value.slice(0, ta.selectionStart);
    var mark = document.createElement('span');
    mark.textContent = '​';
    div.appendChild(mark);
    document.body.appendChild(div);
    var p = { left: mark.offsetLeft, top: mark.offsetTop + mark.offsetHeight };
    div.remove();
    return { left: p.left - ta.scrollLeft, top: p.top - ta.scrollTop };
  }

  function render(items) {
    var list = state.list, cls = list.dataset.optionClass;
    list.textContent = '';
    state.items = items;
    state.active = items.length ? 0 : -1;
    if (!items.length) { close(); return; }
    items.forEach(function (it, i) {
      var li = document.createElement('li');
      li.id = list.id + '-' + i;
      li.setAttribute('role', 'option');
      li.className = cls;
      var lead = document.createElement('span');
      lead.className = 'shrink-0 font-mono text-[11px] text-muted-foreground';
      lead.textContent = it.lead;
      var label = document.createElement('span');
      label.className = 'truncate';
      label.textContent = it.label;
      li.append(lead, label);
      li.addEventListener('mousedown', function (e) { e.preventDefault(); pick(i); });
      list.appendChild(li);
    });
    var ta = state.ta, pt = caretPoint(ta), box = ta.closest('[data-md-editor]').getBoundingClientRect();
    var r = ta.getBoundingClientRect();
    list.style.left = Math.max(0, Math.min(r.left - box.left + pt.left, box.width - 288)) + 'px';
    list.style.top = (r.top - box.top + pt.top + 4) + 'px';
    list.hidden = false;
    ta.setAttribute('aria-expanded', 'true');
    highlight();
  }

  function highlight() {
    Array.prototype.forEach.call(state.list.children, function (li, i) {
      li.setAttribute('aria-selected', i === state.active ? 'true' : 'false');
      if (i === state.active) li.scrollIntoView({ block: 'nearest' });
    });
    if (state.active >= 0) state.ta.setAttribute('aria-activedescendant', state.list.id + '-' + state.active);
  }

  function pick(i) {
    var it = state.items[i], ta = state.ta;
    ta.setRangeText(it.insert + ' ', state.start, ta.selectionStart, 'end');
    close();
    ta.focus();
    ta.dispatchEvent(new Event('input', { bubbles: true }));
  }

  function query(ta, list, trigger, text, start) {
    var mine = ++seq;
    var params = new URLSearchParams({ format: 'json', q: text, mode: trigger === '@' ? 'people' : 'issues' });
    if (owner) params.set('owner', owner);
    if (repo) params.set('repo', repo);
    fetch('/search/palette?' + params, { credentials: 'same-origin', headers: { Accept: 'application/json' } })
      .then(function (r) { return r.ok ? r.json() : null; })
      .then(function (j) {
        if (!j || mine !== seq || document.activeElement !== ta) return;
        var items = trigger === '@'
          ? j.people.concat(j.teams || []).map(function (p) { return { lead: '@', label: p.name, insert: '@' + p.name }; })
          : j.issues.map(function (it) {
            var same = owner && repo && it.ref === owner + '/' + repo + '#' + it.number;
            return { lead: '#' + it.number, label: it.title, insert: same ? '#' + it.number : it.ref };
          });
        state = { ta: ta, list: list, start: start, items: [], active: -1 };
        render(items.slice(0, 8));
      })
      .catch(function () {});
  }

  document.addEventListener('input', function (e) {
    var ta = e.target, ed = ta.closest && ta.closest('[data-md-editor]');
    if (ta.tagName !== 'TEXTAREA' || !ed) return;
    var list = ed.querySelector('[data-md-suggest]');
    if (!list) return;
    wire(ta, list);
    var m = ta.value.slice(0, ta.selectionStart).match(TOKEN);
    clearTimeout(timer);
    // People need two characters before the search answers; # alone lists the repository's latest.
    if (!m || (m[2] === '@' && m[3].length < 2) || (m[2] === '#' && !repo && !m[3])) { seq++; close(); return; }
    var start = ta.selectionStart - m[3].length - 1;
    timer = setTimeout(function () { query(ta, list, m[2], m[3], start); }, 150);
  });

  document.addEventListener('keydown', function (e) {
    if (!state || e.target !== state.ta) return;
    var n = state.items.length;
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      state.active = (state.active + (e.key === 'ArrowDown' ? 1 : -1) + n) % n;
      highlight();
    } else if ((e.key === 'Enter' || e.key === 'Tab') && state.active >= 0 && !e.shiftKey && !e.metaKey && !e.ctrlKey) {
      e.preventDefault();
      pick(state.active);
    } else if (e.key === 'Escape') {
      // Inside a dialog, Esc closes the list and not the dialog.
      e.preventDefault();
      e.stopPropagation();
      close();
    }
  }, true);

  document.addEventListener('focusout', function (e) { if (state && e.target === state.ta) close(); });
  document.addEventListener('click', function (e) { if (state && e.target !== state.ta) close(); });
})();
