// The commit page's changed-file outline (components.FileOutline): a sticky column at lg, a collapsed <details> below
// it, and aria-current="location" on the entry of the diff nearest the top. The links work without this script.
(function () {
  var nav = document.currentScript.closest('nav');
  var outline = nav.querySelector('details');
  var wide = window.matchMedia('(min-width: 1024px)');
  function fit() {
    outline.open = wide.matches;
  }
  fit();
  wide.addEventListener('change', fit);
  outline.querySelector('summary').addEventListener('click', function (e) {
    if (wide.matches) e.preventDefault();
  });

  var links = Array.prototype.slice.call(nav.querySelectorAll('a[href^="#diff-"]'));
  var diffs = [];
  var CURRENT_LINE = 80;
  var current = null;
  function mark() {
    var at = 0;
    for (var i = 0; i < diffs.length; i++) {
      if (diffs[i] && diffs[i].getBoundingClientRect().top <= CURRENT_LINE) at = i;
    }
    // At the bottom of the page the last diffs can't reach the line, so a jump to one of them names it.
    var root = document.documentElement;
    if (window.innerHeight + window.scrollY >= root.scrollHeight - 2) {
      at = Math.max(at, diffs.indexOf(document.getElementById(location.hash.slice(1))));
    }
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
