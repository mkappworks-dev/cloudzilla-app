// A "·" between meta items is an item of its own, so a wrapping line can end or start on it ("siteadmin ·",
// "· opened 18 minutes ago"). This hides a separator at a line's edge; the line break already divides the items.
// A separator ending a line hides with visibility, so nothing reflows; one starting a line is removed, which pulls its
// line left but nothing up, since the wider item after it did not fit on the line above either.
(function () {
  function separators() {
    return Array.prototype.filter.call(document.querySelectorAll('[aria-hidden="true"]'), function (el) {
      return el.childElementCount === 0 && el.textContent.trim() === '·';
    });
  }
  function box(node, last) {
    var rects;
    if (node.nodeType === 3) {
      if (!node.textContent.trim()) return null;
      var range = document.createRange();
      range.selectNodeContents(node);
      rects = range.getClientRects();
    } else if (node.nodeType === 1) {
      rects = node.getClientRects();
    } else return null;
    for (var i = 0; i < rects.length; i++) {
      var r = rects[last ? rects.length - 1 - i : i];
      if (r.width || r.height) return r;
    }
    return null;
  }
  function beside(el, before) {
    for (var n = before ? el.previousSibling : el.nextSibling; n; n = before ? n.previousSibling : n.nextSibling) {
      var r = box(n, before);
      if (r) return r;
    }
    return null;
  }
  function apart(a, b) {
    return a.bottom <= b.top + 1 || a.top >= b.bottom - 1;
  }
  function fit() {
    var seps = separators();
    seps.forEach(function (el) {
      if (!el.hasAttribute('data-sep-edge')) return;
      el.removeAttribute('data-sep-edge');
      el.style.display = '';
      el.style.visibility = '';
    });
    var marks = seps.map(function (el) {
      var r = box(el, false);
      if (!r) return null;
      var prev = beside(el, true);
      var next = beside(el, false);
      if (prev && apart(prev, r)) return 'start';
      if (next && apart(next, r)) return 'end';
      return null;
    });
    seps.forEach(function (el, i) {
      if (!marks[i]) return;
      el.setAttribute('data-sep-edge', marks[i]);
      if (marks[i] === 'start') el.style.display = 'none';
      else el.style.visibility = 'hidden';
    });
  }
  var lastWidth = window.innerWidth;
  window.addEventListener('resize', function () {
    if (window.innerWidth === lastWidth) return;
    lastWidth = window.innerWidth;
    fit();
  });
  document.addEventListener('htmx:after:settle', fit);
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', fit);
  else fit();
  if (document.fonts && document.fonts.ready) document.fonts.ready.then(fit);
})();
