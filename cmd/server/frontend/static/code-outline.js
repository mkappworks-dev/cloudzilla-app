(function () {
  var button = document.querySelector('[data-outline-open]'), column = document.querySelector('[data-outline-column]'), box = document.getElementById('outline-box');
  if (!button || !column || !box) return;
  var wide = matchMedia('(min-width: 1280px)');
  var FILTER_ABOVE = 20, READING_LINE = 90, SETTLES_WITHIN = 200;
  var url = button.dataset.outlineUrl;
  var host = null, answer = null, asked = null, links = [], targets = [], current = null, jumped = null, landed = 0, settles = 0;

  function template(id) { return document.getElementById(id).content.cloneNode(true); }
  function preview() { return document.getElementById('blob-pane-preview'); }

  function nameOf(heading) {
    var picture = heading.querySelector('img[alt]');
    return heading.textContent.trim() || (picture ? picture.alt.trim() : '');
  }

  function headings() {
    var found = Array.from(preview().querySelectorAll('h1[id], h2[id], h3[id], h4[id], h5[id], h6[id]'));
    var top = Math.min.apply(null, found.map(function (h) { return +h.tagName[1]; }));
    var list = template('outline-headings');
    list.querySelector('ul').replaceChildren.apply(list.querySelector('ul'), found.filter(nameOf).map(function (h) {
      var li = template('outline-heading').firstElementChild, link = li.querySelector('a'), depth = h.tagName[1] - top;
      li.dataset.depth = depth;
      link.setAttribute('href', '#' + h.id);
      link.title = link.querySelector('[data-outline-name]').textContent = nameOf(h);
      link.style.paddingLeft = 10 + depth * 14 + 'px';
      return li;
    }));
    return list;
  }

  function load() {
    if (asked) return;
    var mine = asked = new AbortController();
    paint(template('outline-loading'));
    fetch(url, { signal: asked.signal }).then(function (res) {
      if (res.ok) return res.text().then(function (html) { answer = html; });
      if (res.status === 503) return template('outline-busy');
      if (res.status === 429) return failure('That was a lot of outlines. Wait a minute first.');
      if (res.status === 404) return failure('This file isn’t available any more.');
      return failure('That didn’t work (HTTP ' + res.status + ').');
    }).catch(function (e) {
      if (e.name !== 'AbortError') return failure('That didn’t reach the server.');
    }).then(function (problem) {
      if (asked !== mine) return;
      asked = null;
      if (answer !== null) fill(); else if (problem) paint(problem);
    });
  }
  function failure(message) {
    var p = template('outline-error');
    p.querySelector('[data-outline-message]').textContent = message;
    return p;
  }

  function fill() {
    if (!url) { paint(headings()); return; }
    if (answer === null) { load(); return; }
    var page = document.createElement('template');
    page.innerHTML = answer;
    paint(page.content);
  }

  function paint(content) {
    var body = host.querySelector('[data-outline-body]'), focused = host.contains(document.activeElement);
    body.replaceChildren(content);
    links = Array.from(body.querySelectorAll('[data-outline-row]'));
    targets = links.map(function (a) { return document.getElementById(a.getAttribute('href').slice(1)); });
    if (links.length > FILTER_ABOVE) {
      body.prepend(template('outline-filter'));
      body.append(template('outline-no-match'));
    }
    current = null;
    arrived();
    if (host === box) czPopdown.place();
    if (focused) enter();
  }

  function filter(typed) {
    var q = typed.trim().toLowerCase(), items = Array.from(host.querySelectorAll('li')), any = !q;
    items.forEach(function (li) {
      var name = li.querySelector('[data-outline-name]');
      li.hidden = !!q && (!name || name.textContent.toLowerCase().indexOf(q) < 0);
      any = any || !li.hidden;
    });
    for (var i = items.length - 1, depth = 0; i >= 0; i--) {
      if (+items[i].dataset.depth < depth) items[i].hidden = false;
      if (!items[i].hidden) depth = +items[i].dataset.depth;
    }
    host.querySelector('[data-outline-no-match]').hidden = any;
  }

  // The names are in the order of the file, so their places only go up.
  function lastAbove(line) {
    var from = 0, to = targets.length;
    while (from < to) {
      var middle = (from + to) >> 1;
      if (targets[middle] && targets[middle].getBoundingClientRect().top <= line) from = middle + 1; else to = middle;
    }
    return from - 1;
  }

  function mark() {
    if (!host || !links.length) return;
    var at = targets[0] && targets[0].offsetParent ? jumped === null ? lastAbove(READING_LINE) : jumped : -1;
    var next = links[at] || null;
    if (next === current) return;
    if (current) current.removeAttribute('aria-current');
    current = next;
    if (!next) return;
    next.setAttribute('aria-current', 'location');
    if (!next.offsetParent) return;
    var list = next.closest('ul'), top = next.offsetTop, bottom = top + next.offsetHeight;
    if (top < list.scrollTop) list.scrollTop = top - 40;
    else if (bottom > list.scrollTop + list.clientHeight) list.scrollTop = bottom - list.clientHeight + 40;
  }

  // The line in the address stays marked until the reader scrolls: a jump puts it in the middle, not at the top.
  function arrived() {
    if (jumped === null || !links[jumped] || links[jumped].getAttribute('href') !== location.hash) {
      jumped = links.findIndex(function (a) { return a.getAttribute('href') === location.hash; });
      if (jumped < 0) jumped = null;
      else settle();
    }
    mark();
  }

  function settle() { landed = scrollY; settles = performance.now() + SETTLES_WITHIN; }
  function scrolled() {
    if (performance.now() < settles) landed = scrollY;
    else if (Math.abs(scrollY - landed) > 2) jumped = null;
  }

  function enter() {
    var to = current || links[0] || host.querySelector('[data-outline-retry], [data-outline-hide], [data-popdown-close]');
    to.focus({ preventScroll: true });
  }

  function show() {
    column.hidden = false;
    remember(1);
    button.setAttribute('aria-expanded', 'true');
    host = column;
    column.querySelector('[data-outline-hide]').focus({ preventScroll: true });
    fill();
  }
  function hide() {
    var inside = column.contains(document.activeElement);
    column.hidden = true;
    remember(0);
    leave();
    button.setAttribute('aria-expanded', 'false');
    if (inside) button.focus({ preventScroll: true });
  }
  function leave() {
    host = null;
    links = targets = [];
    if (asked) asked.abort();
    asked = null;
  }
  function remember(open) { document.cookie = 'cz_outline=' + open + '; path=/; SameSite=Lax'; }

  // Below 1280px the button opens the box, which popdown.js does for a button with this attribute.
  function fit() {
    if (box.open) czPopdown.close(box);
    leave();
    if (wide.matches) {
      ['data-popdown-open', 'aria-haspopup', 'aria-controls'].forEach(function (name) { button.removeAttribute(name); });
      button.setAttribute('aria-expanded', String(!column.hidden));
      if (!column.hidden) { host = column; fill(); }
    } else {
      button.dataset.popdownOpen = box.id;
      button.setAttribute('aria-haspopup', 'dialog');
      button.setAttribute('aria-controls', box.id);
      button.setAttribute('aria-expanded', 'false');
    }
  }

  function go(link) {
    var at = links.indexOf(link), id = link.getAttribute('href').slice(1), target = targets[at];
    if (box.open) czPopdown.close(box);
    if (!url && !target.offsetParent) document.getElementById('blob-tab-preview').click();
    whenShown(target, function () {
      jumped = at;
      location.hash = id;
      target.scrollIntoView({ block: url ? 'center' : 'start' });
      settle();
      // A new address takes the focus away.
      if (host === column) link.focus({ preventScroll: true });
      mark();
    });
  }
  // Alpine shows the preview a few frames after the click on its tab.
  function whenShown(target, then, frames) {
    if (target.offsetParent || frames > 30) then();
    else requestAnimationFrame(function () { whenShown(target, then, (frames || 0) + 1); });
  }

  document.addEventListener('click', function (e) {
    if (e.target.closest('[data-outline-open]') && wide.matches) { if (column.hidden) show(); else hide(); return; }
    if (!host || !host.contains(e.target)) return;
    if (e.target.closest('[data-outline-hide]')) { hide(); return; }
    if (e.target.closest('[data-outline-retry]')) { fill(); return; }
    var link = e.target.closest('[data-outline-row]');
    if (!link || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    go(link);
  });
  document.addEventListener('input', function (e) { if (host && e.target.matches('[data-outline-filter]')) filter(e.target.value); });
  box.addEventListener('popdown:open', function () { host = box; fill(); enter(); });
  // Crossing 1024px closes the box and opens it again before this arrives.
  box.addEventListener('popdown:close', function () { if (host === box && !box.open) leave(); });

  document.addEventListener('keydown', function (e) {
    if (!host || !host.contains(e.target) || e.defaultPrevented || e.isComposing || e.metaKey || e.ctrlKey || e.altKey) return;
    var field = e.target.matches('[data-outline-filter]') && e.target;
    if (e.key === 'o' && host === box && !field && !CzShortcuts.off()) { e.preventDefault(); czPopdown.close(box); return; }
    if (e.key === 'Escape') {
      if (field && field.value) { e.preventDefault(); field.value = ''; filter(''); }
      else if (host === column) { e.preventDefault(); document.getElementById('main-content').focus({ preventScroll: true }); }
      return;
    }
    var shown = links.filter(function (a) { return a.offsetParent; }), at = shown.indexOf(document.activeElement);
    if (!shown.length) return;
    if (e.key === 'Enter' && field) { e.preventDefault(); go(shown[0]); return; }
    if (field && e.key !== 'ArrowDown') return;
    var to = { ArrowDown: at + 1, ArrowUp: at - 1, Home: 0, End: shown.length - 1 }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    var above = host.querySelector('[data-outline-filter]');
    if (to < 0 && above) above.focus(); else shown[Math.max(0, Math.min(shown.length - 1, to))].focus();
  });

  var queued = false;
  addEventListener('scroll', function () {
    if (queued || !host) return;
    queued = true;
    requestAnimationFrame(function () { queued = false; scrolled(); mark(); });
  }, { passive: true });
  addEventListener('hashchange', arrived);
  wide.addEventListener('change', fit);
  fit();
})();
