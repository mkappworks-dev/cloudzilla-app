/* The username form and the former names list, mirroring internal/view/pages/username.templ.
 *
 *   CzUsername.form({ id, name, images, onRename })    the rename form
 *   CzUsername.names({ names, own })                   the list; own adds Stop redirecting
 *
 * Both return a DOM node. Load after identity-dialog.js.
 * Mock only: names are checked against a short built-in list, and ?rename=error shows a taken one refused. */
(function () {
  var OUT = 'inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-md font-medium transition-colors disabled:pointer-events-none disabled:border-transparent disabled:bg-muted disabled:text-muted-foreground border border-input bg-card hover:bg-accent hover:text-accent-foreground ';
  var DES = 'inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-md font-medium transition-colors border border-destructive/40 bg-card text-destructive hover:bg-destructive/10 hover:border-destructive ';
  var SM = 'h-8 px-3 text-[13px]';
  var TAKEN = ['paper-planes', 'acme-corp', 'daisy', 'yumi'];
  var RULE = 'Usernames can use letters, numbers, - and _, must start with a letter or number, be at most 39 characters, and can\'t be a reserved name like "admin".';

  document.body.insertAdjacentHTML('beforeend',
    '<dialog id="username-confirm" aria-labelledby="username-confirm-title" class="rounded-lg border border-border bg-popover text-popover-foreground p-0 w-[420px] max-w-[calc(100vw-2rem)] mt-[28vh] mb-auto backdrop:bg-scrim backdrop:backdrop-blur-xs"><div class="p-5">' +
    '<h2 id="username-confirm-title" class="text-base font-semibold tracking-tight mb-1"></h2>' +
    '<p data-msg class="text-[13px] text-muted-foreground leading-relaxed mb-5 whitespace-pre-line wrap-anywhere"></p>' +
    '<div class="flex justify-end gap-2"><button type="button" data-cancel class="inline-flex items-center justify-center rounded-md text-sm font-medium border border-input bg-card hover:bg-accent hover:text-accent-foreground h-9 px-4">Cancel</button>' +
    '<button type="button" data-ok class="inline-flex items-center justify-center rounded-md text-sm font-medium h-9 px-4 bg-destructive-fill text-destructive-fill-foreground hover:bg-destructive-fill/90"></button></div></div></dialog>');
  var dlg = document.getElementById('username-confirm');
  var pending = null;
  dlg.querySelector('[data-cancel]').addEventListener('click', function () { dlg.close(); });
  dlg.querySelector('[data-ok]').addEventListener('click', function () { dlg.close('confirm'); });
  dlg.addEventListener('close', function () {
    var f = pending;
    pending = null;
    if (f && dlg.returnValue === 'confirm') f();
  });
  function confirmThen(title, msg, label, done) {
    dlg.querySelector('h2').textContent = title;
    dlg.querySelector('[data-msg]').textContent = msg;
    dlg.querySelector('[data-ok]').textContent = label;
    pending = done;
    dlg.returnValue = '';
    dlg.showModal();
  }

  function effect(images) {
    return 'Old links and git remotes keep redirecting to the new name until somebody else takes the old one, which nobody can for 90 days. ' +
      'Access tokens limited to repositories under the old name stop reaching them.' +
      (images ? ' Container images keep working under the old name for just as long, so change it in pull commands and deployments.' : '');
  }

  function form(o) {
    var f = document.createElement('form');
    f.className = 'space-y-1.5';
    f.innerHTML =
      '<label for="' + o.id + '" class="block text-sm font-medium">Username</label><div data-error class="empty:hidden"></div>' +
      '<div class="flex flex-wrap items-end gap-3"><div class="flex min-w-0 flex-1 items-center gap-2 max-sm:basis-full"><span class="max-w-1/2 truncate font-mono text-[13px] text-muted-foreground" title="/">/</span>' +
      '<input id="' + o.id + '" type="text" name="username" required autocomplete="off" spellcheck="false" aria-describedby="' + o.id + '-paths" class="h-9 min-w-0 flex-1 rounded-md border border-input bg-field px-3 py-1 text-sm font-mono shadow-xs focus:outline-hidden focus:ring-2 focus:ring-ring"/></div>' +
      '<button type="submit" class="' + OUT + 'h-9 px-4 text-sm">Rename</button></div>' +
      '<dl id="' + o.id + '-paths" class="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5 py-1 text-[12px]"><dt class="text-muted-foreground">Now</dt><dd data-now class="min-w-0 wrap-anywhere font-mono text-foreground"></dd>' +
      '<dt class="text-muted-foreground">New</dt><dd class="min-w-0"><span data-hint class="text-muted-foreground">Change the name to enable Rename.</span><span data-new class="wrap-anywhere font-mono text-foreground"></span></dd></dl>' +
      '<p class="text-[12px] text-muted-foreground"><span data-effect></span> Update your remotes with <span class="font-mono">git remote set-url</span> when convenient.</p>';
    var input = f.querySelector('input'), current = o.name;
    var at = function (k) { return f.querySelector('[data-' + k + ']'); };
    at('effect').textContent = effect(o.images);
    input.value = current;
    function paths() {
      var same = input.value === current;
      f.querySelector('button').disabled = same;
      at('now').textContent = '/' + current;
      at('hint').hidden = !same;
      at('new').hidden = same;
      at('new').textContent = '/' + input.value;
    }
    function error(msg) {
      at('error').innerHTML = msg ? '<div class="rounded-md border border-destructive/30 bg-destructive/10 text-destructive text-xs p-3" role="alert"></div>' : '';
      if (msg) at('error').firstChild.textContent = msg;
    }
    function refusal(n) {
      if (!/^[A-Za-z0-9][A-Za-z0-9_-]{0,38}$/.test(n) || n === 'admin') return RULE;
      return TAKEN.indexOf(n.toLowerCase()) < 0 ? '' : 'That username is taken.';
    }
    input.addEventListener('input', paths);
    f.addEventListener('submit', function (e) {
      e.preventDefault();
      e.stopPropagation();
      confirmThen('Rename this account?', 'From /' + current + '\nTo /' + input.value + '\n\n' + effect(o.images), 'Rename', function () {
        CzIdentity.ask('Rename', function () {
          var msg = refusal(input.value);
          error(msg);
          if (msg) return;
          var old = current;
          current = input.value;
          paths();
          czToast('Account renamed');
          if (o.onRename) o.onRename(old, current);
        });
      });
    });
    if (/[?&]rename=error\b/.test(location.search)) {
      input.value = 'paper-planes';
      error(refusal(input.value));
    }
    paths();
    return f;
  }

  function names(o) {
    var ul = document.createElement('ul');
    ul.className = 'divide-y divide-border';
    o.names.forEach(function (n) { ul.appendChild(item(n, o.own)); });
    return ul;
  }

  function item(n, own) {
    var li = document.createElement('li');
    li.className = 'flex flex-wrap items-center justify-between gap-3 py-3 last:pb-0';
    function draw() {
      li.innerHTML = '<div class="min-w-0"><p class="font-mono text-[13px] wrap-anywhere"></p><p class="mt-0.5 text-[12px] text-muted-foreground"></p></div><div class="flex flex-wrap items-center gap-2"></div>';
      li.querySelector('p').textContent = n.name;
      li.querySelectorAll('p')[1].textContent = (n.until ? 'Held until ' + n.until + '.' : 'Anyone can take it now.') +
        (n.orphaned ? ' Its account was deleted.' : n.redirects ? ' Redirects here.' : ' No longer redirects.');
      if (own && n.redirects) {
        button('Stop redirecting', OUT, function () {
          confirmThen('Stop redirecting @' + n.name + '?', 'Links, git remotes and container images under @' + n.name + ' stop working, and CODEOWNERS lines that name it are ignored. You can\'t turn this back on.' +
            (n.until ? ' Nobody else can take the name before ' + n.until + '.' : ''), 'Stop redirecting', function () {
            n.redirects = false;
            czToast('Redirects stopped');
            if (n.until) draw(); else li.remove();
          });
        });
      }
      if (n.until) {
        button('Release', DES, function () {
          confirmThen('Release @' + n.name + '?', 'Anyone can take @' + n.name + ' right away.' +
            (n.redirects && !n.orphaned ? ' Its links, git remotes and container images stop working.' : ''), 'Release', function () {
            CzIdentity.ask('Release', function () { li.remove(); czToast('Username released'); });
          });
        });
      }
    }
    function button(label, cls, done) {
      var b = document.createElement('button');
      b.type = 'button';
      b.className = cls + SM;
      b.textContent = label;
      b.setAttribute('aria-label', label + ' ' + n.name);
      b.addEventListener('click', done);
      li.lastChild.appendChild(b);
    }
    draw();
    return li;
  }

  window.CzUsername = { form: form, names: names };
})();
