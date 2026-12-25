(function () {
  var state = new URLSearchParams(location.search).get('imports');
  if (!state) return;
  var RUNNING = [['busy', 'cloudzilla', 'Importing comments · from github.com', 'running'], ['waiting', 'ingest-pipeline', 'Waiting for GitHub, goes on by itself', 'waiting'], ['paused', 'runner', 'Paused: GitHub refused the token.', 'paused']];
  var ENDED = [['partly', 'loom', "Complete, but 14 things didn't arrive", 'report'], ['done', 'dotfiles', 'Complete · from gitlab.com', 'done'], ['failed', 'old-notes', "Failed: GitHub has no such repository, or the token can't read it.", 'failed']];
  function rows(list) {
    return '<ul class="divide-y divide-border' + (list === ENDED ? ' border-t border-border' : '') + '">' + list.map(function (r) {
      return '<li class="relative flex items-center gap-3 px-4 py-3 hover:bg-accent">' + window.czImportIcon(r[0], 'h-7 w-7', 14) +
        '<div class="min-w-0 flex-1"><a href="repo_import.html?id=1&state=' + r[3] + '" class="text-[13.5px] font-medium wrap-anywhere hover:underline after:absolute after:inset-0 focus-visible:outline-hidden focus-visible:after:ring-2 focus-visible:after:ring-inset focus-visible:after:ring-ring"><span class="font-normal text-muted-foreground">malith/</span>' + r[1] + '</a>' +
        '<p class="mt-0.5 truncate text-[12.5px] text-muted-foreground">' + r[2] + '</p></div><span class="shrink-0 text-[12px] text-muted-foreground" aria-hidden="true">' + (list === ENDED || r[0] === 'paused' ? 'Details' : 'Progress') + ' →</span></li>';
    }).join('') + '</ul>';
  }
  var running = state === 'running';
  document.getElementById('imports').innerHTML = '<section class="mb-6 overflow-hidden rounded-md border border-border bg-card" aria-labelledby="imports-title"><h2 id="imports-title" class="border-b border-border px-4 py-2 text-[12px] font-medium">Imports</h2>' +
    (running ? rows(RUNNING) : '') + '<details class="group' + (running ? ' border-t border-border' : '') + '"><summary class="flex cursor-pointer select-none items-center gap-2 px-4 py-2.5 text-[12.5px] text-muted-foreground hover:bg-accent hover:text-foreground list-none [&::-webkit-details-marker]:hidden focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring">' +
    '<span aria-hidden="true" class="inline-block transition-transform motion-reduce:transition-none group-open:rotate-90">▸</span>' + ENDED.length + ' ended in the last 7 days</summary>' + rows(ENDED) + '</details></section>';
})();
