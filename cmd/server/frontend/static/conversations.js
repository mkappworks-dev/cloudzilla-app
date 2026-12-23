(function () {
  if (window.czConversations) { window.czConversations(); return; }
  var KEY = 'cz-conversation-order';
  // By id, because the answer to a request replaces its card.
  var pinned = new Set();

  function el(id) { return document.getElementById(id); }
  function details(card) { return card.querySelector(':scope > details'); }
  function openCards() { return Array.from(el('conv-open-list').children); }
  function anyFolded() { return openCards().some(function (c) { return !details(c).open; }); }

  function place(list, cards) {
    cards.forEach(function (card, i) {
      if (list.children[i] !== card) list.insertBefore(card, list.children[i] || null);
    });
  }

  function withNew() { return Array.from(document.querySelectorAll('#conversations [data-conv][data-new]')); }

  function labelFold() {
    var fold = el('conversation-fold');
    fold.hidden = !openCards().length;
    fold.textContent = anyFolded() ? 'Expand all' : 'Collapse all';
    el('conversation-new').hidden = !withNew().length;
  }

  function sync() {
    var root = el('conversations');
    if (!root) return;
    var newest = el('conversation-order').value !== 'oldest';
    var cards = Array.from(root.querySelectorAll('[data-conv]')).sort(function (a, b) {
      // Reading a card must not move it, so this goes by what was new when the page loaded.
      return pinned.has(b.id) - pinned.has(a.id) || (a.dataset.kind === 'code') - (b.dataset.kind === 'code')
        || (newest ? b.dataset.at - a.dataset.at : a.dataset.at - b.dataset.at);
    });
    ['open', 'resolved'].forEach(function (group) {
      var mine = cards.filter(function (c) { return ('resolved' in c.dataset) === (group === 'resolved'); });
      place(el('conv-' + group + '-list'), mine);
      el('conv-' + group).hidden = !mine.length;
      el('conv-' + group).querySelector('[data-group-count]').textContent = mine.length;
    });
    el('conv-none').hidden = cards.length > 0;
    document.querySelectorAll('[data-conversation-count]').forEach(function (n) {
      n.textContent = cards.length;
      n.hidden = !cards.length;
    });
    look(cards);
    labelFold();
  }

  function look(cards) {
    var row = el('look-comments');
    if (!row) return;
    var open = cards.filter(function (c) { return !('resolved' in c.dataset); });
    var code = open.filter(function (c) { return c.dataset.kind === 'code'; }).length;
    var last = Array.from(document.querySelectorAll('[data-conv] li:not([data-deleted]) time')).reduce(function (a, b) {
      return a && Date.parse(a.dateTime) >= Date.parse(b.dateTime) ? a : b;
    }, null);
    var tag = document.querySelector('[data-new-total]'), fresh = tag ? +tag.dataset.newTotal : 0, live = 'live' in row.dataset;
    var title = !cards.length ? 'No comments yet'
      : !live ? cards.length + (cards.length === 1 ? ' comment' : ' comments and reviews')
      : open.length ? open.length + ' unresolved' + (code ? ', ' + code + ' on code' : '') : 'All resolved';
    row.querySelector('[data-look-title]').textContent = fresh ? fresh + (fresh === 1 ? ' new comment' : ' new comments') : title;
    row.querySelector('[data-look-note]').textContent = fresh && live ? title
      : cards.length && last ? 'Last comment ' + last.textContent : 'Start a conversation';
    var icon = row.querySelector('[data-look-icon]').classList;
    ['bg-primary/80', 'text-primary-foreground'].forEach(function (c) { icon.toggle(c, fresh > 0); });
    ['bg-muted', 'text-muted-foreground'].forEach(function (c) { icon.toggle(c, !fresh); });
  }

  function show(card, comment) {
    if (card.offsetHeight > innerHeight) (comment || card).scrollIntoView({ block: 'start' });
    else card.scrollIntoView({ block: 'center' });
    var box = details(card);
    box.classList.add('ring-2', 'ring-ring');
    setTimeout(function () { box.classList.remove('ring-2', 'ring-ring'); }, 1500);
  }

  function follow() {
    if (!/^#(comment|thread|conversation)-\d+$/.test(location.hash)) return;
    var target = el(location.hash.slice(1));
    var card = target && target.closest('[data-conv]');
    if (!card) return;
    details(card).open = true;
    show(card, target);
  }

  function start() {
    if (!el('conversations')) return;
    pinned = new Set(withNew().map(function (c) { return c.id; }));
    try { if (localStorage.getItem(KEY) === 'oldest') el('conversation-order').value = 'oldest'; } catch (e) {}
    sync();
    follow();
  }

  document.addEventListener('change', function (e) {
    if (e.target.id !== 'conversation-order') return;
    try { localStorage.setItem(KEY, e.target.value); } catch (err) {}
    sync();
  });
  document.addEventListener('click', function (e) {
    if (e.target.closest('#conversation-new') || e.target.closest('#look-comments[href^="#"]') && withNew().length) {
      e.preventDefault();
      var fresh = withNew();
      fresh.forEach(function (c) { details(c).open = true; });
      return fresh[0].querySelector('summary').focus();
    }
    if (!e.target.closest('#conversation-fold')) return;
    var open = anyFolded();
    openCards().forEach(function (c) { details(c).open = open; });
  });
  document.addEventListener('toggle', function (e) {
    if (!e.target.matches('#conversations [data-conv] > details')) return;
    if (e.target.open && 'new' in e.target.parentElement.dataset) window.czSeen.see(e.target.parentElement);
    labelFold();
  }, true);
  document.addEventListener('conversation:seen', function (e) {
    var card = e.detail;
    if (!card.matches('[data-conv]')) return;
    card.querySelector('[data-new-tag]').remove();
    card.querySelector('[data-newest-new]').remove();
    card.querySelector('[data-excerpt]').hidden = false;
    look(Array.from(document.querySelectorAll('#conversations [data-conv]')));
  });
  addEventListener('hashchange', follow);

  document.addEventListener('htmx:after:swap', function (e) {
    if (!el('conversations')) return;
    var target = e.detail && e.detail.ctx && e.detail.ctx.target;
    var id = typeof target === 'string' ? target.replace(/^#/, '') : target && target.id;
    var added = id === 'conv-open-list';
    var card = added ? el(id).firstElementChild : el(id || '');
    var mine = added || /^(thread|conversation)-\d+$/.test(id || '');
    var focused = document.activeElement;
    sync();
    if (!mine) return;
    if (card && card.contains(focused)) focused.focus({ preventScroll: true });
    setTimeout(function () {
      if (added && card) show(card);
      if (document.activeElement !== document.body) return;
      var to = card ? card.querySelector('summary') : document.querySelector('#conversations h2');
      if (!card) to.tabIndex = -1;
      to.focus({ preventScroll: true });
    });
  });

  window.czConversations = start;
  start();
})();
