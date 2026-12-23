// Folds long lists in a sidebar ([data-fold] holds how many show) and the far ends of a Stack. Without it they all show.
(function () {
  if (window.czSidebarFolds) { window.czSidebarFolds(); return; }
  // By page and list, so that a list an edit swapped out stays as the reader left it, and another pull request of the
  // Stack opens folded.
  var opened = {};

  function button(list, chip) {
    var btn = document.createElement('button');
    btn.type = 'button';
    btn.dataset.foldToggle = '';
    btn.className = (chip ? 'h-6 px-1.5 rounded-full border border-border bg-muted ' : 'mt-1.5 self-start rounded-sm ') + 'text-xs font-medium text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';
    if (!chip) { list.after(btn); return btn; }
    var holder = document.createElement(list.tagName === 'UL' ? 'li' : 'span');
    holder.dataset.foldHolder = '';
    holder.append(btn);
    list.append(holder);
    return btn;
  }

  function foldList(list) {
    var key = location.pathname + '#' + list.closest('[id]').id;
    var chip = 'foldChip' in list.dataset;
    var items = Array.from(list.children).filter(function (el) { return !('foldHolder' in el.dataset); });
    var max = +list.dataset.fold;
    var rest = items.length - max;
    if (rest < 2) return;
    var open = !!opened[key];
    var btn = chip ? list.querySelector('[data-fold-toggle]') : list.nextElementSibling;
    btn = btn || button(list, chip);
    btn.onclick = function () { opened[key] = !opened[key]; foldList(list); };
    items.forEach(function (el, i) { el.style.display = !open && i >= max ? 'none' : ''; });
    btn.setAttribute('aria-expanded', open);
    btn.textContent = open ? 'Show less' : chip ? '+' + rest : 'Show ' + rest + ' more';
    if (chip) btn.setAttribute('aria-label', open ? 'Show less' : 'Show ' + rest + ' more');
    var count = list.closest('section').querySelector('[data-fold-count]');
    if (count) count.textContent = items.length;
  }

  function foldStack(more) {
    var side = more.dataset.stackMore;
    var key = location.pathname + '#stack-' + side;
    var far = more.parentElement.querySelectorAll('[data-stack-far="' + side + '"]');
    var btn = more.firstElementChild;
    more.hidden = far.length < 2;
    if (more.hidden) return;
    far.forEach(function (li) { li.hidden = !opened[key]; });
    btn.setAttribute('aria-expanded', !!opened[key]);
    btn.querySelector('[data-stack-more-text]').textContent = opened[key] ? 'Show less' : 'Show ' + far.length + ' more ' + side;
    btn.onclick = function () { opened[key] = !opened[key]; foldStack(more); };
  }

  function fold() {
    document.querySelectorAll('[data-fold]').forEach(foldList);
    document.querySelectorAll('[data-stack-more]').forEach(foldStack);
  }

  document.addEventListener('htmx:after:swap', fold);
  window.czSidebarFolds = fold;
  fold();
})();
