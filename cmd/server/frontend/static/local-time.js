// Turns the server's UTC <time datetime> text into the viewer's zone and keeps relative text current. The server
// renders every form in UTC (internal/view/timefmt), so with JS off the page still reads correctly.
(function () {
  var MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
  var DATETIME = /^[A-Z][a-z]{2} \d{1,2}, \d{4} \d{2}:\d{2} UTC$/;
  var CLOCK = /^\d{2}:\d{2} UTC$/;
  var PAST = /^(.*?)(just now|yesterday|\d+ (?:minute|hour|day)s? ago)$/;
  var FUTURE = /^(.*?)(in a moment|in \d+ (?:minute|hour|day)s?)$/;
  var MINUTE = 60e3, HOUR = 60 * MINUTE, DAY = 24 * HOUR;

  var zone = '';
  try {
    zone = new Intl.DateTimeFormat('en-US', { timeZoneName: 'short' }).formatToParts(new Date())
      .filter(function (p) { return p.type === 'timeZoneName'; })[0].value;
  } catch (e) {}

  function pad(n) { return n < 10 ? '0' + n : '' + n; }
  function clock(d) { return pad(d.getHours()) + ':' + pad(d.getMinutes()) + (zone ? ' ' + zone : ''); }
  // Mirrors timefmt.DateTime: the tooltip is always the server-comparable instant.
  function utcDateTime(d) { return utcDate(d) + ' ' + pad(d.getUTCHours()) + ':' + pad(d.getUTCMinutes()) + ' UTC'; }
  function localDate(d) { return MONTHS[d.getMonth()] + ' ' + d.getDate() + ', ' + d.getFullYear(); }
  function localDateTime(d) { return localDate(d) + ' ' + clock(d); }
  function utcDate(d) { return MONTHS[d.getUTCMonth()] + ' ' + d.getUTCDate() + ', ' + d.getUTCFullYear(); }
  function count(n, unit) { return n + ' ' + unit + (n === 1 ? '' : 's'); }

  // Mirrors timefmt.Relative, with the date in the viewer's zone.
  function past(d, now) {
    var ms = now - d;
    if (ms < MINUTE) return 'just now';
    if (ms < HOUR) return count(Math.floor(ms / MINUTE), 'minute') + ' ago';
    if (ms < DAY) return count(Math.floor(ms / HOUR), 'hour') + ' ago';
    if (ms < 2 * DAY) return 'yesterday';
    if (ms < 7 * DAY) return count(Math.floor(ms / DAY), 'day') + ' ago';
    return localDate(d);
  }

  // Mirrors timefmt.Ago.
  function ago(d, now) {
    var ms = now - d;
    if (ms < 7 * DAY) return past(d, now);
    if (ms < 30 * DAY) return count(Math.floor(ms / (7 * DAY)), 'week') + ' ago';
    if (ms < 365 * DAY) return count(Math.floor(ms / (30 * DAY)), 'month') + ' ago';
    return count(Math.floor(ms / (365 * DAY)), 'year') + ' ago';
  }

  // Mirrors view.In.
  function future(d, now) {
    var ms = d - now;
    if (ms < MINUTE) return 'in a moment';
    var m = Math.round(ms / MINUTE);
    if (m < 60) return 'in ' + count(Math.max(m, 1), 'minute');
    var h = Math.round(ms / HOUR);
    if (h < 24) return 'in ' + count(h, 'hour');
    return 'in ' + count(Math.round(ms / DAY), 'day');
  }

  function localize(el) {
    var attr = el.getAttribute('datetime');
    // A bare calendar day has no instant to convert.
    if (attr.indexOf('T') < 0) return;
    var d = new Date(attr);
    if (isNaN(d)) return;
    if (!el.title) el.title = utcDateTime(d);
    if (!el.dataset.localTime) {
      var text = el.textContent.trim(), m;
      if (DATETIME.test(text)) el.dataset.localTime = 'datetime';
      else if (CLOCK.test(text)) el.dataset.localTime = 'clock';
      else if ((m = text.match(PAST))) { el.dataset.localTime = 'past'; el.dataset.localPrefix = m[1]; }
      else if ((m = text.match(FUTURE))) { el.dataset.localTime = 'future'; el.dataset.localPrefix = m[1]; }
      // A due date looks the same and must not move with the viewer, so the day an instant falls on needs an explicit
      // data-local-time="date", or "past" where the server renders timefmt.Relative.
      else el.dataset.localTime = 'fixed';
    }
    var now = Date.now();
    switch (el.dataset.localTime) {
      case 'datetime': el.textContent = localDateTime(d); break;
      case 'date': el.textContent = localDate(d); break;
      case 'clock': el.textContent = clock(d); break;
      case 'ago': el.textContent = ago(d, now); break;
      case 'past': el.textContent = (el.dataset.localPrefix || '') + past(d, now); break;
      case 'future': el.textContent = el.dataset.localPrefix + future(d, now); break;
    }
  }

  function run() {
    document.querySelectorAll('time[datetime]').forEach(localize);
  }
  document.addEventListener('DOMContentLoaded', function () { run(); });
  document.addEventListener('htmx:after:swap', function () { run(); });
  setInterval(function () {
    document.querySelectorAll('time[data-local-time="past"], time[data-local-time="ago"], time[data-local-time="future"]').forEach(localize);
  }, MINUTE);
})();
