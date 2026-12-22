// Markdown heading ids carry a user-content- prefix, but a link from another file or site names the bare heading.
(function () {
  function go() {
    var id;
    try { id = decodeURIComponent(location.hash.slice(1)); } catch (e) { return; }
    if (!id || document.getElementById(id)) return;
    var heading = document.getElementById('user-content-' + id);
    if (heading) heading.scrollIntoView();
  }
  addEventListener('hashchange', go);
  go();
})();
