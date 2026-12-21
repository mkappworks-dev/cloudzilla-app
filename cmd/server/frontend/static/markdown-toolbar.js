// The More menu of a MarkdownEditor's toolbar: a popover, because the editor cards clip their overflow. The browser
// opens and closes it; this keeps it at its button and closes it once a tool is chosen.
(function () {
  var GAP = 4;
  function place(menu) {
    var button = document.querySelector('[popovertarget="' + menu.id + '"]');
    var r = button.getBoundingClientRect();
    if (!r.width) { menu.hidePopover(); return; }
    var above = r.top > window.innerHeight - r.bottom;
    menu.style.top = above ? 'auto' : r.bottom + GAP + 'px';
    menu.style.bottom = above ? window.innerHeight - r.top + GAP + 'px' : 'auto';
    menu.style.right = document.documentElement.clientWidth - r.right + 'px';
    menu.style.maxHeight = (above ? r.top : window.innerHeight - r.bottom) - 2 * GAP + 'px';
  }
  function placeOpen() {
    document.querySelectorAll('[data-md-more]:popover-open').forEach(place);
  }
  document.addEventListener('beforetoggle', function (e) {
    if (e.target.matches('[data-md-more]') && e.newState === 'open') place(e.target);
  }, true);
  window.addEventListener('scroll', placeOpen, true);
  window.addEventListener('resize', placeOpen);
  // Capture, so the menu has given its focus back before the tool moves it to the textarea.
  document.addEventListener('click', function (e) {
    var tool = e.target.closest('[data-md-action], [data-saved-reply-body]');
    var menu = tool && tool.closest('[data-md-more]');
    if (menu) menu.hidePopover();
  }, true);
})();
