/* Mirrors contactBox in internal/view/pages/password_reset.templ, the box forgot password and every dead link share.
 * &contact=none draws it with no published contact: naming the administrators, or no one where the page's instance can
 * send email (named = false). Titles and asks are fixed build-time strings; nothing here takes user input. */
window.czContactBox = function (title, ask, named) {
  var none = new URLSearchParams(location.search).get('contact') === 'none';
  var muted = '<p class="text-muted-foreground">';
  var body = !none
    ? '<p class="break-all font-mono text-[12px] text-muted-foreground">it-help@example.com</p>' +
      '<a href="mailto:it-help@example.com" class="inline-flex items-center justify-center gap-1.5 rounded-md font-medium transition-colors border border-input bg-transparent hover:bg-accent hover:text-accent-foreground h-9 px-4 text-sm w-full">Email the administrator</a>'
    : named === false
      ? muted + 'This instance hasn\'t published a contact address. Ask the person who invited you or an administrator of this instance.</p>'
      : muted + 'This instance hasn\'t published a contact address. Ask the person who invited you, or reach one of its administrators outside Cloudzilla:</p>' +
        '<ul class="list-none space-y-1"><li><a href="profile.html" class="text-foreground hover:underline">malith</a></li></ul>';
  return '<div class="rounded-md border border-border bg-muted/40 p-4 text-sm space-y-2"><p class="font-medium">' + title + '</p>' + body + muted + ask + '</p></div>';
};
