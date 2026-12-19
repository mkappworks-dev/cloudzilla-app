// Stands in for components.ListFilterBar below lg: every filter menu but Sort folds into one Filters disclosure (with the
// number of menus that have a choice) beside Sort, the menus repeated inside it as accordion sections that name their
// values, under a copy of the active chips. Below sm the search field takes its own row. The mocks keep writing their
// filter bars as the desktop row; this rewrites each one, including bars a mock re-renders from its own state.
(function () {
  var SUMMARY = 'cursor-pointer list-none items-center gap-1.5 text-[13px] text-foreground hover:bg-accent [&::-webkit-details-marker]:hidden';
  var CARET = '<svg class="text-muted-foreground" width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><path d="M7 10l5 5 5-5"></path></svg>';
  var ICON = '<svg class="text-muted-foreground" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><path d="M3 5h18M6 12h12M10 19h4"></path></svg>';

  function isSort(d) {
    var s = d.querySelector(':scope > summary');
    return !!s && /^Sort\b/.test(s.textContent.trim());
  }
  function chosen(d) {
    return !!d.querySelector('input:checked');
  }
  // components.menuValue: the checked labels, shown on the accordion row in place of the count.
  function value(menu) {
    return Array.prototype.map.call(menu.querySelectorAll('input:checked'), function (i) {
      var l = i.closest('label');
      var t = l && l.querySelector('.truncate');
      return (t || l || i).textContent.trim();
    }).join(', ');
  }
  function accordion(menu) {
    var d = menu.cloneNode(true);
    d.removeAttribute('open');
    d.className = '';
    var s = d.querySelector(':scope > summary');
    s.className = SUMMARY + ' flex h-10 px-3';
    var v = value(menu);
    if (v) {
      var badge = s.querySelector('.rounded-full');
      if (badge) badge.remove();
      var title = s.firstChild;
      var wrap = document.createElement('span');
      wrap.className = 'shrink-0';
      wrap.textContent = title.textContent.trim();
      s.replaceChild(wrap, title);
      var val = document.createElement('span');
      val.className = 'min-w-0 truncate text-muted-foreground';
      val.innerHTML = '<span aria-hidden="true">· </span>';
      val.appendChild(document.createTextNode(v));
      wrap.after(val);
    }
    var caret = s.querySelector('svg:last-child');
    if (caret) caret.setAttribute('class', 'text-muted-foreground ml-auto');
    var panel = d.querySelector(':scope > form, :scope > div');
    if (panel) panel.className = 'border-t border-border bg-background/40';
    return d;
  }
  function fold(row) {
    if (row.querySelector(':scope > details.lg\\:hidden')) return;
    var search = row.querySelector(':scope > form[role="search"]');
    if (search) search.classList.add('max-sm:basis-full');
    var menus = Array.prototype.filter.call(row.children, function (el) { return el.tagName === 'DETAILS'; });
    var rest = menus.filter(function (d) { return !isSort(d); });
    if (!rest.length) return;
    var sort = menus.filter(isSort)[0] || null;
    var n = rest.filter(chosen).length;
    var phone = document.createElement('details');
    phone.className = 'lg:hidden';
    phone.innerHTML = '<summary class="' + SUMMARY + ' inline-flex h-8 rounded-md border border-input bg-card px-2.5">' + ICON + 'Filters' +
      (n ? '<span class="rounded-full bg-muted px-1.5 font-mono text-xs text-muted-foreground" aria-label="' + n + (n === 1 ? ' filter' : ' filters') + ' set">' + n + '</span>' : '') +
      CARET + '</summary>' +
      '<div class="absolute inset-x-0 top-full z-50 mt-1.5 sm:left-auto sm:w-80 max-h-[70dvh] overflow-y-auto divide-y divide-border rounded-md border border-border bg-popover text-popover-foreground shadow-md"></div>';
    var panel = phone.lastElementChild;
    var chips = row.nextElementSibling && row.nextElementSibling.querySelectorAll('a[aria-label^="Remove filter"]');
    if (chips && chips.length) {
      var top = document.createElement('div');
      top.className = 'flex flex-wrap items-center gap-1.5 px-3 py-2.5 text-[12px]';
      chips.forEach(function (c) { top.appendChild(c.cloneNode(true)); });
      panel.appendChild(top);
    }
    rest.forEach(function (d) {
      d.classList.add('max-lg:hidden');
      panel.appendChild(accordion(d));
    });
    row.insertBefore(phone, sort);
    document.addEventListener('click', function (e) {
      if (phone.open && !phone.contains(e.target)) phone.open = false;
    });
  }
  function all() {
    document.querySelectorAll('#list-filter-search').forEach(function (input) {
      var form = input.closest('form[role="search"]');
      if (form && form.parentElement) fold(form.parentElement);
    });
  }
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', all);
  else all();
  new MutationObserver(all).observe(document.documentElement, { childList: true, subtree: true });
})();
