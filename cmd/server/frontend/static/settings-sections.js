// Settings pages show one section at a time. The aside[aria-label="Settings sections"] menus link to #anchors in the
// content column (the aside's next sibling); each anchor starts a group that runs up to the next anchor's top-level
// block, so a marker <div id> followed by its card works, and anchors sharing one block (the danger zone) share it.
// Without this script every section stays visible, as before.
(function () {
  var aside = document.querySelector('aside[aria-label="Settings sections"]');
  if (!aside || new URLSearchParams(location.search).has('frag')) return;
  var col = aside.nextElementSibling;
  var links = Array.prototype.slice.call(aside.querySelectorAll('a[href^="#"]'));
  if (!col || links.length < 2) return;

  function top(el) {
    while (el && el.parentElement !== col) el = el.parentElement;
    return el;
  }
  var starts = [];
  links.forEach(function (a) {
    var t = top(document.getElementById(a.getAttribute('href').slice(1)));
    if (t && starts.indexOf(t) < 0) starts.push(t);
  });
  if (!starts.length) return;
  var groups = new Map();
  var cur = null;
  Array.prototype.slice.call(col.children).forEach(function (k) {
    if (starts.indexOf(k) >= 0) {
      cur = k;
      groups.set(k, []);
    }
    if (cur) groups.get(cur).push(k);
  });
  function groupOf(el) {
    var t = top(el);
    var found = null;
    groups.forEach(function (els, s) {
      if (els.indexOf(t) >= 0) found = s;
    });
    return found;
  }

  // Many saves redirect to the bare page; reopening the last section viewed here keeps the user where they were.
  var KEY = 'cz-settings-section:' + location.pathname;
  function remember(id) {
    try { sessionStorage.setItem(KEY, id); } catch (e) { /* storage blocked */ }
  }
  function recall() {
    try { return sessionStorage.getItem(KEY) || ''; } catch (e) { return ''; }
  }

  var row = aside.querySelector('[data-scroll-strip]');
  var picker = aside.querySelector('[data-settings-picker]');
  var current = aside.querySelector('[data-settings-current]');
  function style(a, on) {
    var danger = a.classList.contains('text-destructive');
    if (on) a.setAttribute('aria-current', 'page');
    else a.removeAttribute('aria-current');
    a.classList.toggle('bg-accent', on && !danger);
    a.classList.toggle('bg-destructive/10', on && danger);
    a.classList.toggle('font-medium', on);
    a.classList.toggle('text-foreground', on && !danger);
    a.classList.toggle('text-muted-foreground', !on && !danger);
  }

  function show(id, scroll) {
    var target = id ? document.getElementById(id) : null;
    var start = target ? groupOf(target) : null;
    if (!start) {
      start = starts[0];
      target = null;
    }
    groups.forEach(function (els, s) {
      els.forEach(function (el) { el.style.display = s === start ? '' : 'none'; });
    });
    // The highlighted link is the one for the requested anchor, else the first link into this group. The strip and
    // the phone picker each hold a copy of every link, so both copies are styled.
    var active = null;
    links.forEach(function (a) {
      var el = document.getElementById(a.getAttribute('href').slice(1));
      if (!active && target && el === target) active = a;
    });
    if (!active) {
      links.forEach(function (a) {
        if (!active && groupOf(document.getElementById(a.getAttribute('href').slice(1))) === start) active = a;
      });
    }
    var href = active ? active.getAttribute('href') : null;
    links.forEach(function (a) { style(a, a.getAttribute('href') === href); });
    if (row && window.czScrollStripCenter) window.czScrollStripCenter(row);
    if (current && active) current.textContent = active.dataset.label || active.textContent.trim();
    if (picker) picker.open = false;
    if (href) remember(href.slice(1));
    if (!scroll) return;
    var narrow = !matchMedia('(min-width: 1024px)').matches;
    var el = target && target !== start ? target : col;
    var y = el.getBoundingClientRect().top + window.scrollY - (narrow ? aside.offsetHeight + 12 : 16);
    if (el !== col || col.getBoundingClientRect().top < 0) window.scrollTo(0, Math.max(0, y));
  }

  links.forEach(function (a) {
    a.addEventListener('click', function (e) {
      if (e.metaKey || e.ctrlKey || e.shiftKey) return;
      e.preventDefault();
      history.pushState(null, '', a.getAttribute('href'));
      show(a.getAttribute('href').slice(1), true);
    });
  });
  if (picker) {
    document.addEventListener('click', function (e) {
      if (picker.open && !picker.contains(e.target)) picker.open = false;
    });
    picker.addEventListener('keydown', function (e) {
      if (e.key !== 'Escape' || !picker.open) return;
      picker.open = false;
      picker.querySelector('summary').focus();
    });
  }
  window.addEventListener('popstate', function () { show(location.hash.slice(1), false); });
  window.addEventListener('hashchange', function () { show(location.hash.slice(1), true); });
  show(location.hash.slice(1) || recall(), !!location.hash);
})();
