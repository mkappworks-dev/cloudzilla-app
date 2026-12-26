// The browser's half of every passkey ceremony. CzPasskeys.answer() resolves to the JSON the server verifies.
(function () {
  function bytes(text) {
    var raw = atob(text.replace(/-/g, '+').replace(/_/g, '/'));
    return Uint8Array.from(raw, function (c) { return c.charCodeAt(0); });
  }

  function text(buffer) {
    var raw = '';
    new Uint8Array(buffer).forEach(function (b) { raw += String.fromCharCode(b); });
    return btoa(raw).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
  }

  function decode(options) {
    var ids = function (list) { return (list || []).map(function (c) { return Object.assign({}, c, { id: bytes(c.id) }); }); };
    var out = Object.assign({}, options, { challenge: bytes(options.challenge) });
    if (options.user) out.user = Object.assign({}, options.user, { id: bytes(options.user.id) });
    if (options.excludeCredentials) out.excludeCredentials = ids(options.excludeCredentials);
    if (options.allowCredentials) out.allowCredentials = ids(options.allowCredentials);
    return out;
  }

  // By hand rather than credential.toJSON(): older browsers lack it, and some password managers' credentials break it.
  function encode(credential) {
    var r = credential.response, body = { clientDataJSON: text(r.clientDataJSON) };
    if (r.attestationObject) {
      body.attestationObject = text(r.attestationObject);
      body.transports = r.getTransports ? r.getTransports() : [];
    } else {
      body.authenticatorData = text(r.authenticatorData);
      body.signature = text(r.signature);
      if (r.userHandle) body.userHandle = text(r.userHandle);
    }
    var props = (credential.getClientExtensionResults() || {}).credProps;
    return JSON.stringify({
      id: credential.id, rawId: text(credential.rawId), type: credential.type,
      authenticatorAttachment: credential.authenticatorAttachment || undefined,
      clientExtensionResults: props ? { credProps: { rk: props.rk } } : {},
      response: body
    });
  }

  function csrf() {
    var m = document.cookie.match(/(?:^|; )csrf_token=([^;]*)/);
    return m ? decodeURIComponent(m[1]) : '';
  }

  function supported() { return !!(window.PublicKeyCredential && navigator.credentials); }

  function say(error) {
    switch (error && error.name) {
      case 'NotAllowedError': return "No passkey was used. Try again, or use another way.";
      case 'InvalidStateError': return 'This device already has a passkey for your account.';
      case 'NotSupportedError':
      case 'ConstraintError': return "This security key can't be used: it can't store a passkey, or can't check that it's you with a PIN or fingerprint.";
      case 'SecurityError': return "Passkeys don't work at this address.";
      case 'Refused': return error.message;
    }
    return 'Something went wrong with the passkey. Please try again.';
  }

  function refused(message) {
    var e = new Error(message);
    e.name = 'Refused';
    return e;
  }

  function answer(url, fields) {
    return fetch(url, {
      method: 'POST', credentials: 'same-origin', body: new URLSearchParams(fields || {}),
      headers: { 'X-CSRF-Token': csrf(), 'Accept': 'application/json' }
    }).then(function (res) {
      return res.json().catch(function () { return {}; }).then(function (data) {
        if (!res.ok || !data.publicKey) throw refused(data.error || (res.status === 429 ? 'Too many tries. Wait a minute, then try again.' : 'Something went wrong. Please try again.'));
        return navigator.credentials.get({ publicKey: decode(data.publicKey) });
      });
    }).then(encode);
  }

  window.CzPasskeys = { supported: supported, answer: answer, say: say };

  // Passkeys work at server.base_url alone, and only the browser knows which address the page was opened at.
  function settle(root) {
    root.querySelectorAll('[data-passkey-origin]').forEach(function (el) {
      var origin = el.getAttribute('data-passkey-origin');
      if (!origin) return;
      var elsewhere = location.origin !== origin, unsupported = !elsewhere && !supported();
      if (!elsewhere && !unsupported) return;
      el.querySelectorAll('[data-passkey-here]').forEach(function (b) {
        if (b.closest('form[data-confirm-identity]')) b.disabled = true;
        else b.hidden = true;
      });
      el.querySelectorAll(elsewhere ? '[data-passkey-elsewhere]' : '[data-passkey-unsupported]').forEach(function (n) { n.hidden = false; });
      el.querySelectorAll('[data-passkey-same-page]').forEach(function (a) { a.href = origin + location.pathname + location.search + location.hash; });
    });
  }
  settle(document);

  document.addEventListener('click', function (e) {
    var button = e.target.closest('[data-passkey-use]');
    if (!button) return;
    var form = button.form, slot = button.closest('[data-passkey-origin]').querySelector('[data-passkey-error]');
    var replaced = Array.from(form.querySelectorAll('[data-passkey-instead]')).filter(function (f) { return f.required; }), send = form.querySelector('[data-passkey-send]'), fields = {};
    var require = function (on) { replaced.forEach(function (field) { field.required = on; }); };
    slot.textContent = '';
    require(false);
    if (!form.reportValidity()) { require(true); return; }
    if (send) fields[send.name] = send.value;
    button.disabled = true;
    answer(button.getAttribute('data-passkey-use'), fields).then(function (passkey) {
      form.elements.passkey.value = passkey;
      var submitter = form.querySelector('[data-passkey-submitter]');
      // Disabled until another factor is given, and a disabled button's value isn't sent.
      if (submitter) submitter.disabled = false;
      form.requestSubmit(submitter);
      form.elements.passkey.value = '';
    }).catch(function (error) {
      slot.textContent = say(error);
      require(true);
    }).finally(function () { button.disabled = false; });
  });

  var save = document.getElementById('passkey-save');
  if (!save) return;
  var note = document.getElementById('passkey-continue'), slot = document.getElementById('passkeys-error');

  // A passkey made after the server forgot the challenge would stay on the device and never work, so every prompt ends first.
  function create(options, deadline) {
    var left = deadline - Date.now();
    if (note) note.hidden = true;
    slot.textContent = '';
    if (left < 20000) {
      slot.textContent = 'That took too long, and no passkey was added. Choose Add a passkey to start again.';
      return;
    }
    navigator.credentials.create({ publicKey: Object.assign(decode(options), { timeout: left }) }).then(function (credential) {
      save.elements.passkey.value = encode(credential);
      save.requestSubmit();
    }).catch(function (error) {
      // Safari refuses the same way when the click is too long ago as when the user cancels, so both offer a fresh click.
      if (error.name === 'NotAllowedError' && note) {
        note.hidden = false;
        var button = note.querySelector('button');
        button.onclick = function () { create(options, deadline); };
        button.focus();
        return;
      }
      document.dispatchEvent(new CustomEvent('toast', { detail: { type: 'error', message: say(error) } }));
    });
  }

  // finally:request, not after:request: the identity dialog closes on it, and the browser's prompt needs the page behind it.
  document.addEventListener('htmx:finally:request', function (e) {
    var ctx = e.detail.ctx;
    if (!ctx.sourceElement || ctx.sourceElement.id !== 'passkey-add') return;
    if (!ctx.response || ctx.response.status !== 200 || (ctx.hx && ctx.hx.retarget)) return;
    var options = JSON.parse(ctx.text).publicKey;
    create(options, Date.now() + options.timeout - 10000);
  });
})();
