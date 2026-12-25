(function () {
  var state = new URLSearchParams(location.search).get('imports');
  if (!state) return;
  var RUNNING = [['busy', 'cloudzilla', 'Importing comments · from github.com', 'running'], ['waiting', 'ingest-pipeline', 'Waiting for GitHub, goes on by itself', 'waiting'], ['paused', 'runner', 'Paused: GitHub refused the token.', 'paused']];
  var ENDED = [['partly', 'loom', "Complete, but 14 things didn't arrive", 'report'], ['done', 'dotfiles', 'Complete · from gitlab.com', 'done'], ['failed', 'old-notes', "Failed: GitHub has no such repository, or the token can't read it.", 'failed']];
  var jobs = { running: RUNNING.slice(0, 1), mixed: RUNNING.concat(ENDED), ended: ENDED.slice(0, 1) }[state];
  if (!jobs) return;
  var label = { running: '1 import running', mixed: jobs.length + ' imports', ended: '1 import finished' }[state];
  var box = document.getElementById('imports');
  box.hidden = false;
  box.innerHTML = '<button type="button" id="imports-button" aria-controls="imports-menu" aria-expanded="false" class="inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-md font-medium transition-colors border border-input bg-card hover:bg-accent hover:text-accent-foreground h-8 px-3 text-xs">' +
    '<svg class="text-warning" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><path d="M12 3v12M7 10l5 5 5-5M4 20h16"></path></svg>' + label +
    '<svg class="text-muted-foreground" width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true" focusable="false"><path d="M7 10l5 5 5-5"></path></svg></button>' +
    '<div id="imports-menu" class="hidden absolute left-0 sm:left-auto sm:right-0 top-full mt-1.5 z-50 w-[min(24rem,calc(100vw-3rem))] max-h-96 overflow-y-auto rounded-md border border-border bg-popover text-popover-foreground shadow-md"><ul class="divide-y divide-border" aria-labelledby="imports-button">' +
    jobs.map(function (r) {
      return '<li class="relative flex items-center gap-3 px-4 py-3 hover:bg-accent">' + window.czImportIcon(r[0], 'h-7 w-7', 14) +
        '<div class="min-w-0 flex-1"><a href="repo_import.html?id=1&state=' + r[3] + '" class="text-[13.5px] font-medium wrap-anywhere hover:underline after:absolute after:inset-0 focus-visible:outline-hidden focus-visible:after:ring-2 focus-visible:after:ring-inset focus-visible:after:ring-ring"><span class="font-normal text-muted-foreground">malith/</span>' + r[1] + '</a>' +
        '<p class="mt-0.5 truncate text-[12.5px] text-muted-foreground">' + r[2] + '</p></div><span class="shrink-0 text-[12px] text-muted-foreground" aria-hidden="true">' + (ENDED.indexOf(r) >= 0 || r[0] === 'paused' ? 'Details' : 'Progress') + ' →</span></li>';
    }).join('') + '</ul></div>';
  var button = box.firstChild, menu = box.lastChild;
  function open(on) { menu.classList.toggle('hidden', !on); button.setAttribute('aria-expanded', String(on)); }
  document.addEventListener('click', function (e) { if (!menu.contains(e.target)) open(button.contains(e.target) && menu.classList.contains('hidden')); });
  box.addEventListener('keydown', function (e) { if (e.key === 'Escape') open(false); });
})();
