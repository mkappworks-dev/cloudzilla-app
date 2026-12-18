// The commit page's changed-file outline (components.FileOutline): a sticky column at lg; below it a closed <details>
// that sticks to the top of the viewport and names the current file. aria-current="location" marks the entry of the
// diff nearest the top. The links work without this script.
(function () {
  var nav = document.currentScript.closest('nav');
  var outline = nav.querySelector('details');
  var currentPath = nav.querySelector('[data-outline-current]');
  var wide = window.matchMedia('(min-width: 1024px)');
  // Below lg the stuck outline covers the top of the viewport, so a jump must land below it. A constant, not the
  // outline's height, because the current-path line appears only after the jump has scrolled.
  var NARROW_SCROLL_PADDING = '5.5rem';
  nav.dataset.js = '';
  function fit() {
    outline.open = wide.matches;
    document.documentElement.style.scrollPaddingTop = wide.matches ? '' : NARROW_SCROLL_PADDING;
  }
  fit();
  wide.addEventListener('change', fit);
  outline.querySelector('summary').addEventListener('click', function (e) {
    if (wide.matches) e.preventDefault();
  });

  var links = Array.prototype.slice.call(nav.querySelectorAll('a[href^="#diff-"]'));
  links.forEach(function (a) {
    a.addEventListener('click', function () {
      if (!wide.matches) outline.open = false;
    });
  });
  var diffs = [];
  var CURRENT_LINE = 80;
  var current = null;
  function mark() {
    // Below lg a jump puts a diff the scroll padding plus its scroll-mt-4 down, so the line sits just under that.
    var line = wide.matches ? CURRENT_LINE : parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) + 24;
    var at = 0;
    for (var i = 0; i < diffs.length; i++) {
      if (diffs[i] && diffs[i].getBoundingClientRect().top <= line) at = i;
    }
    // At the bottom of the page the last diffs can't reach the line, so a jump to one of them names it.
    var root = document.documentElement;
    if (window.innerHeight + window.scrollY >= root.scrollHeight - 2) {
      at = Math.max(at, diffs.indexOf(document.getElementById(location.hash.slice(1))));
    }
    // Above the first diff the outline itself is the context, so the summary names no file.
    var inDiffs = diffs[0] && diffs[0].getBoundingClientRect().top <= line;
    currentPath.textContent = inDiffs ? links[at].title : '';
    if (current === links[at]) return;
    if (current) current.removeAttribute('aria-current');
    current = links[at];
    current.setAttribute('aria-current', 'location');
    if (wide.matches && nav.scrollHeight > nav.clientHeight) current.scrollIntoView({ block: 'nearest' });
  }
  var queued = false;
  function queue() {
    if (queued) return;
    queued = true;
    requestAnimationFrame(function () {
      queued = false;
      mark();
    });
  }
  // The outline precedes the diffs, so they exist only once the document is parsed.
  document.addEventListener('DOMContentLoaded', function () {
    diffs = links.map(function (a) {
      return document.getElementById(a.getAttribute('href').slice(1));
    });
    window.addEventListener('scroll', queue, { passive: true });
    window.addEventListener('hashchange', queue);
    mark();
  });
})();
