// "attributes=on" in the hash marks files of a diff, as .gitattributes would. diff-page.js asks czDiffMark for its badges.
(function () {
  var on = /(^#|&)attributes=on(&|$)/.test(location.hash);
  var BADGES = {
    generated: '<span title=".gitattributes marks this file as generated" CLASS>Generated</span>',
    diffOff: '<span title=".gitattributes turns off the diff of this file" CLASS>Diff off</span>',
  };
  window.czDiffMark = function (kind) {
    return on && kind ? BADGES[kind].replace('CLASS', 'class="inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-full border font-medium h-[18px] px-1.5 text-[10px] bg-foreground/8 text-foreground/75 border-foreground/15"') : '';
  };
  document.querySelectorAll('[data-mock-mark]').forEach(function (file) {
    var badge = window.czDiffMark(file.dataset.mockMark);
    if (!badge) return;
    file.querySelector('.diff-file-toggle').insertAdjacentHTML('afterend', badge);
    if ('mockUnresolved' in file.dataset) return;
    file.querySelector('.diff-file-body').classList.add('hidden');
    file.querySelector('.diff-file-caret').style.transform = 'rotate(-90deg)';
    file.querySelector('.diff-file-toggle').setAttribute('aria-expanded', 'false');
  });
})();
