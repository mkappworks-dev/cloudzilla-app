// Findings still open on the desktop routes, recorded per route, theme, rule and selector. Remove an entry with its
// fix; axe.spec.js fails when the list is longer than MAX_ALLOWED, so it can only shrink.
export const MAX_ALLOWED = 8;

const reasons = {
  list: 'Kanban cards are <li role="button">, which the list rule rejects; kanban.js keys on the <li>, so the markup needs its own change.',
  'nested-interactive': 'The diff file header is a role="button" that holds the viewed checkbox and links; splitting it changes the keyboard model of the Files tab.',
};

const entries = [
  ...['dark', 'light'].flatMap(theme => [1, 2, 3].map(col => ['project board', theme, 'list', `section[aria-labelledby="col-${col}"] > .space-y-2.min-h-2[data-cards=""]`])),
  ['pull files', 'dark', 'nested-interactive', '#file-lib\\%2Fpayload_fetch\\.rb'],
  ['pull files', 'light', 'nested-interactive', '#file-lib\\%2Fpayload_fetch\\.rb'],
];

export const allowlist = entries.map(([route, theme, rule, target]) => ({
  route, theme, rule, target, reason: reasons[rule],
}));
