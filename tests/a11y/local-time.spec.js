import { test, expect } from '@playwright/test';
import { fileURLToPath } from 'node:url';

const script = fileURLToPath(new URL('../../cmd/server/frontend/static/local-time.js', import.meta.url));
const LATE = '2026-12-27T23:30:00Z', EARLY = '2026-12-28T04:30:00Z';

const cases = [
  ['an instant', `<time datetime="${LATE}" data-local-time="date">Dec 27, 2026</time>`, 'Dec 28, 2026', 'Dec 27, 2026'],
  ['an instant early in the UTC day', `<time datetime="${EARLY}" data-local-time="date">Dec 28, 2026</time>`, 'Dec 28, 2026', 'Dec 27, 2026'],
  ['a relative time past its week', `<time datetime="${LATE}" data-local-time="past">Dec 27, 2026</time>`, 'Dec 28, 2026', 'Dec 27, 2026'],
  ['a due date', '<time datetime="2026-12-28T00:00:00Z">Dec 28, 2026</time>', 'Dec 28, 2026', 'Dec 28, 2026'],
  ['a bare day', '<time datetime="2026-12-28">Dec 28, 2026</time>', 'Dec 28, 2026', 'Dec 28, 2026'],
];

for (const [zone, column] of [['Europe/Berlin', 2], ['America/Los_Angeles', 3]]) {
  test.describe(zone, () => {
    test.use({ timezoneId: zone });
    for (const c of cases) {
      test(c[0], async ({ page }) => {
        await page.clock.setFixedTime('2027-01-20T12:00:00Z');
        await page.setContent(c[1]);
        await page.addScriptTag({ path: script });
        await page.evaluate(() => document.dispatchEvent(new Event('DOMContentLoaded')));
        await expect(page.locator('time')).toHaveText(c[column]);
      });
    }
  });
}
