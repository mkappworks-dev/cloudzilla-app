window.czImportIcon = function (mood, size, px) {
  var tone = {
    busy: 'bg-muted text-foreground', waiting: 'bg-muted text-muted-foreground', stopped: 'bg-muted text-muted-foreground', paused: 'bg-warning/15 text-warning',
    partly: 'bg-warning/15 text-warning', failed: 'bg-destructive/15 text-destructive', done: 'bg-success/15 text-success'
  }[mood];
  var cross = '<path d="M7 7l10 10M17 7L7 17"></path>';
  var shape = {
    busy: '<path d="M21 12a9 9 0 11-6.219-8.56"></path>', waiting: '<circle cx="12" cy="12" r="9"></circle><path d="M12 7v5l3 2"></path>', paused: '<path d="M9 6v12M15 6v12"></path>',
    failed: cross, stopped: cross, partly: '<path d="M12 6v7M12 17v.5"></path>', done: '<path d="M5 12.5l4.5 4.5L19 7.5"></path>'
  }[mood];
  return '<span class="grid shrink-0 place-items-center rounded-full ' + size + ' ' + tone + '" aria-hidden="true"><svg class="' + (mood === 'busy' ? 'motion-safe:animate-spin' : '') +
    '" width="' + px + '" height="' + px + '" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" focusable="false">' + shape + '</svg></span>';
};
