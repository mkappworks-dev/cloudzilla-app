// Findings still open on the desktop routes, recorded per route, theme, rule and selector. Remove an entry with its
// fix; axe.spec.js fails when the list is longer than MAX_ALLOWED, so it can only shrink.
export const MAX_ALLOWED = 0;

// Each rule an entry names needs a reason here; an entry without one doesn't match.
const reasons = {};

const entries = [];

export const allowlist = entries.map(([route, theme, rule, target]) => ({
  route, theme, rule, target, reason: reasons[rule],
}));
