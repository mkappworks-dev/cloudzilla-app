/* The identity dialog ("Confirm it's you", or "Too many attempts" after too many wrong attempts), mirroring internal/view/components/identity_dialog.templ.
 *
 *   <script src="identity-dialog.js"></script>            after field-validation.js
 *   <form data-confirm-identity="Add key">                 asks before the form is submitted again
 *   <form data-confirm-identity="…" data-confirm-password> the same, for an action a passkey can't confirm
 *   window.CZ_CONFIRM_FACTORS = { code: true }            before the script: also asks for a two-factor code
 *   CzIdentity.factors({ code: true })                    switches that on or off later, as turning 2FA on does; { passkey: true } offers a passkey
 *   CzIdentity.ask('Delete account', function () {})      for a mock that submits without a form
 *
 * Mock only: any password but "wrong" confirms, and ?identity_error=1 opens the dialog on the first confirming form
 * with that refusal showing; ?identity_locked=1 opens it locked after too many wrong attempts. The markup is a fixed build-time template; nothing here takes user input. */
(function () {
  var factors = window.CZ_CONFIRM_FACTORS || {};
  var BTN = 'inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-md font-medium transition-colors disabled:pointer-events-none disabled:border-transparent disabled:bg-muted disabled:text-muted-foreground h-9 px-4 text-sm ';
  var EYE = '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" class="group-aria-pressed:hidden"><path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12z"></path><circle cx="12" cy="12" r="3"></circle></svg>' +
    '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" class="hidden group-aria-pressed:block"><path d="M17.94 17.94A10.07 10.07 0 0112 19c-6.4 0-10-7-10-7a18.45 18.45 0 015.06-5.94M9.9 4.24A9.12 9.12 0 0112 4c6.4 0 10 7 10 7a18.5 18.5 0 01-2.16 3.19m-6.72-1.07a3 3 0 11-4.24-4.24"></path><line x1="2" y1="2" x2="22" y2="22"></line></svg>';
  var PASSKEY = '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false"><circle cx="9" cy="7" r="4"></circle><path d="M2 21v-2a5 5 0 0 1 5-5h4"></path><circle cx="17.5" cy="13.5" r="2.5"></circle><path d="M17.5 16v6l1.8-1.6-1.3-1.4 1.3-1.4"></path></svg>';
  var STAR = ' <span class="text-destructive" aria-hidden="true">*</span>';

  var html =
    '<dialog id="cz-identity-dialog" class="rounded-lg border border-border bg-popover text-popover-foreground p-0 w-[480px] max-w-[calc(100vw-2rem)] max-h-[calc(100dvh-2rem)] overflow-y-auto mt-[28vh] mb-auto translate-y-[min(0px,calc(100dvh-28vh-1rem-100%))] backdrop:bg-scrim backdrop:backdrop-blur-xs open:animate-in" aria-labelledby="cz-identity-dialog-title">' +
    '<form method="dialog" data-validate novalidate>' +
    '<div class="sticky top-0 z-10 bg-popover flex flex-col gap-1 p-5 border-b border-border"><h2 id="cz-identity-dialog-title" class="text-base font-semibold leading-tight"><span data-identity-open>Confirm it\'s you</span><span data-identity-lockout hidden>Too many attempts</span></h2><p class="text-[13px] text-muted-foreground leading-snug"><span id="cz-identity-needs" data-identity-open></span><span data-identity-lockout hidden>Confirming your identity is locked for this account. If you can\'t wait, sign out or reset your password.</span></p></div>' +
    '<div class="p-5 text-sm"><div class="flex flex-col gap-3"><div data-identity-locked class="empty:hidden"></div><div id="cz-identity-passkey" hidden class="flex flex-col gap-3"><button type="button" class="' + BTN + 'w-full border border-input bg-card hover:bg-accent hover:text-accent-foreground">' + PASSKEY + 'Use a passkey</button><div data-identity-open class="flex items-center gap-3 text-[12px] text-muted-foreground"><span class="flex-1 h-px border-t border-border"></span><span>or</span><span class="flex-1 h-px border-t border-border"></span></div></div>' +
    '<div data-identity-open class="flex flex-wrap items-end gap-3">' +
    '<div data-field class="min-w-0 basis-full"><label for="cz-identity-password" class="block text-[12px] font-medium text-muted-foreground mb-1.5">Current password' + STAR + '</label>' +
    '<div class="relative"><input type="password" autocomplete="current-password" class="h-9 w-full bg-field border border-input rounded-md pl-3 pr-10 text-[13px] text-foreground focus:outline-hidden focus:border-ring aria-invalid:border-destructive aria-invalid:focus:border-destructive [&::-ms-reveal]:hidden" id="cz-identity-password" name="password" required />' +
    '<button type="button" data-password-reveal aria-label="Show password" title="Show password" aria-pressed="false" class="group absolute inset-y-0 right-0 grid w-9 place-items-center rounded-r-md text-muted-foreground hover:text-foreground focus-visible:outline-solid focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring">' + EYE + '</button></div></div>' +
    '<div data-field id="cz-identity-code-field"><label for="cz-identity-code" class="block text-[12px] font-medium text-muted-foreground mb-1.5">Two-factor code' + STAR + '</label>' +
      '<input id="cz-identity-code" name="code" type="text" inputmode="numeric" pattern="[0-9]*" data-pattern-message="Use the digits only." maxlength="6" required autocomplete="one-time-code" placeholder="000000" class="h-9 w-32 font-mono text-center text-base bg-field border border-input rounded-md px-3 text-foreground focus:outline-hidden focus:border-ring" /></div>' +
    '</div></div></div>' +
    '<div class="sticky bottom-0 z-10 bg-popover flex items-center justify-end gap-2 p-5 border-t border-border">' +
    '<button class="' + BTN + 'border border-input bg-card hover:bg-accent hover:text-accent-foreground" data-identity-cancel type="button">Cancel</button>' +
    '<a href="login.html" class="' + BTN + 'border border-input bg-card hover:bg-accent hover:text-accent-foreground" data-identity-lockout hidden>Sign out</a>' +
    '<a href="forgot_password.html" class="' + BTN + 'bg-primary text-primary-foreground hover:bg-primary/90" data-identity-lockout hidden>Reset password</a>' +
    '<button class="' + BTN + 'bg-primary text-primary-foreground hover:bg-primary/90" data-identity-ok data-identity-open type="submit">Confirm</button></div>' +
    '</form></dialog>';
  document.body.insertAdjacentHTML('beforeend', html);

  var dlg = document.getElementById('cz-identity-dialog');
  var box = dlg.querySelector('form');
  var okBtn = dlg.querySelector('[data-identity-ok]');
  var pw = document.getElementById('cz-identity-password');
  var pending = null;
  var resubmitting = null;
  var REFUSED = "Your password or two-factor code was incorrect. Nothing was changed.";

  function open(label, done, reset) {
    pending = { done: done, reset: reset };
    okBtn.textContent = label || 'Confirm';
    box.reset();
    if (window.CzFields) CzFields.clearAll(box);
    dlg.returnValue = '';
    dlg.showModal();
  }
  function refuse() {
    if (window.CzFields) CzFields.show(pw, REFUSED);
    pw.focus();
    pw.select();
  }
  function setFactors(change) { draw(factors = Object.assign({}, factors, change)); }
  function draw(next) {
    document.getElementById('cz-identity-passkey').hidden = !next.passkey;
    var code = document.getElementById('cz-identity-code');
    code.closest('[data-field]').hidden = !next.code;
    code.required = !!next.code;
    document.getElementById('cz-identity-needs').textContent = 'This action needs ' + (next.passkey ? 'a passkey, or ' : '') + (next.code ? 'your password and a two-factor code' : 'your password') + '.';
  }
  setFactors(factors);
  window.CzIdentity = { ask: function (label, done) { open(label, done, null); }, factors: setFactors };

  document.addEventListener('submit', function (e) {
    var form = e.target;
    if (!form.matches || !form.matches('form[data-confirm-identity]') || form === resubmitting) return;
    e.preventDefault();
    e.stopPropagation();
    var submitter = e.submitter;
    draw(form.hasAttribute('data-confirm-password') ? Object.assign({}, factors, { passkey: false }) : factors);
    open(form.getAttribute('data-confirm-identity'), function () {
      resubmitting = form;
      try { form.requestSubmit(submitter); } finally { resubmitting = null; }
    }, form.hasAttribute('data-confirm-reset') ? form : null);
  }, true);

  dlg.querySelector('[data-identity-cancel]').addEventListener('click', function () { dlg.close(); });
  document.querySelector('#cz-identity-passkey button').addEventListener('click', function () {
    if (!pending) return;
    var done = pending.done;
    pending = null;
    dlg.close('confirmed');
    if (done) done();
  });
  dlg.querySelector('[data-password-reveal]').addEventListener('click', function () {
    var b = this, show = pw.type === 'password';
    pw.type = show ? 'text' : 'password';
    b.setAttribute('aria-pressed', show);
    b.setAttribute('aria-label', show ? 'Hide password' : 'Show password');
    b.title = b.getAttribute('aria-label');
  });
  box.addEventListener('submit', function (e) {
    e.preventDefault();
    if (!pending) return;
    if (pw.value === 'wrong') { refuse(); return; }
    var done = pending.done;
    pending = null;
    dlg.close('confirmed');
    if (done) done();
  });
  dlg.addEventListener('close', function () {
    if (dlg.returnValue === 'confirmed') return;
    var reset = pending && pending.reset;
    pending = null;
    if (reset) reset.reset();
  });

  if (/[?&]identity_locked=1(&|$)/.test(location.search)) {
    var form1 = document.querySelector('form[data-confirm-identity]');
    open(form1 ? form1.getAttribute('data-confirm-identity') : 'Confirm', null, null);
    dlg.querySelector('[data-identity-locked]').innerHTML = '<div class="rounded-md border border-destructive/30 bg-destructive/10 text-destructive text-xs p-3" role="alert" data-reauth-locked>Too many incorrect passwords. Try again <time datetime="2026-11-07T07:42:00Z">in 12 minutes</time>, at <time datetime="2026-11-07T07:42:00Z">Nov 7, 2026 07:42 UTC</time>.</div>';
    box.querySelectorAll('input, [data-password-reveal]').forEach(function (el) { el.disabled = true; });
    okBtn.disabled = true;
    if (factors.passkey) dlg.querySelector('p [data-identity-lockout]').textContent = 'Passwords and codes are locked for this account. You can still use a passkey.';
    dlg.querySelectorAll('[data-identity-open]').forEach(function (el) { el.hidden = true; });
    dlg.querySelectorAll('[data-identity-lockout]').forEach(function (el) { el.hidden = false; });
    dlg.querySelector('[data-identity-cancel]').focus();
  }
  if (/[?&]identity_error=1(&|$)/.test(location.search)) {
    var first = document.querySelector('form[data-confirm-identity]');
    open(first ? first.getAttribute('data-confirm-identity') : 'Confirm', null, null);
    pw.value = 'wrong';
    refuse();
  }
})();
