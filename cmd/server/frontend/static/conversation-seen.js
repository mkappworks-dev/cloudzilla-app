// Records which conversations the viewer has seen and takes their new comments off the counts. A conversation with new
// comments carries data-new and data-seen-url: a card on the Conversation tab, a thread's row on Files changed.
(function () {
  if (window.czSeen) { window.czSeen.start(); return; }
  var READ_AFTER = 3000;
  var onScreen = new IntersectionObserver(function (entries) {
    entries.forEach(function (e) { if (e.isIntersecting) see(e.target.closest('[data-new]')); });
  }, { rootMargin: '-10% 0px' });

  // On screen, not just opened: "Expand all" opens cards nobody has scrolled to yet.
  var reader = new IntersectionObserver(function (entries) {
    entries.forEach(function (e) {
      var row = e.target;
      clearTimeout(row.readTimer);
      if (e.isIntersecting) row.readTimer = setTimeout(function () { read(row); }, READ_AFTER);
    });
  }, { rootMargin: '-10% 0px' });

  function read(row) {
    reader.unobserve(row);
    var pill = row.querySelector('[data-new-pill]');
    if (!pill) return;
    pill.classList.add('opacity-0');
    setTimeout(function () { pill.remove(); }, 500);
  }

  function total() {
    var tag = document.querySelector('[data-new-total]');
    return tag ? +tag.dataset.newTotal : 0;
  }

  function see(el) {
    if (!el) return;
    var left = total() - el.dataset.new;
    var csrf = (document.cookie.match(/csrf_token=([^;]+)/) || [])[1] || '';
    fetch(el.dataset.seenUrl, { method: 'POST', keepalive: true, headers: { 'X-CSRF-Token': csrf } }).catch(function () {});
    delete el.dataset.new;
    var tag = document.querySelector('[data-new-total]');
    if (tag && left > 0) {
      tag.dataset.newTotal = left;
      tag.firstElementChild.textContent = left + ' new';
    } else if (tag) tag.remove();
    document.dispatchEvent(new CustomEvent('conversation:seen', { detail: el }));
  }

  // A folded thread's row hides its card, which then never comes on screen.
  function start() {
    document.querySelectorAll('tr[data-new] [data-thread-card]').forEach(function (card) { onScreen.observe(card); });
    document.querySelectorAll('[data-new-comment]').forEach(function (row) { reader.observe(row); });
  }

  window.czSeen = { start: start, see: see, total: total };
  start();
})();
