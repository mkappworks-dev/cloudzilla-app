import { test, expect } from '@playwright/test';
import fs from 'node:fs';

const column = (page, name) => page.getByRole('region', { name });
const titles = (page, name) => column(page, name).locator('[data-card-open-trigger]');
const cardTitled = (page, title) => page.locator('[data-card-id]', { hasText: `Open card: ${title}` });
const moveSaved = page => page.waitForResponse(r => r.request().method() === 'PATCH');

// Opens a board of its own: To do holds One, Two and Three, Done holds Four and Five.
test.beforeEach(async ({ page, context }) => {
  const { ownRepo } = JSON.parse(fs.readFileSync('.cache/fixtures.json', 'utf8'));
  await page.goto(`${ownRepo}/projects`);
  const csrf = (await context.cookies()).find(c => c.name === 'csrf_token')?.value ?? '';
  const post = async (path, data) => {
    const res = await page.request.post(`/api/repos${ownRepo}/projects${path}`, { headers: { 'X-CSRF-Token': csrf }, data });
    expect(res.ok(), await res.text()).toBe(true);
    return res.json();
  };
  const project = await post('', { name: 'a11y card moves' });
  for (const [name, cards] of [['To do', ['One', 'Two', 'Three']], ['Done', ['Four', 'Five']]]) {
    const col = await post(`/${project.id}/columns`, { name });
    for (const title of cards) await post(`/${project.id}/cards`, { column_id: col.id, title });
  }
  await page.goto(`${ownRepo}/projects/${project.id}`);
  await expect(titles(page, 'Done')).toHaveText([/Four/, /Five/]);
});

test('a card moves to another column and back using its menu', async ({ page }) => {
  const card = cardTitled(page, 'Two');
  const trigger = card.getByRole('button', { name: 'Card actions' });
  const targets = card.getByRole('group', { name: 'Move to column' }).getByRole('menuitem');
  for (const to of ['Done', 'To do']) {
    await trigger.press('Enter');
    await expect(targets).toHaveText([to]);
    const saved = moveSaved(page);
    await targets.press('Enter');
    expect((await saved).ok()).toBe(true);
    await expect(titles(page, to).last()).toHaveText(/Two/);
    await expect(trigger).toBeFocused();
  }
  await page.reload();
  await expect(titles(page, 'To do')).toHaveText([/One/, /Three/, /Two/]);
});

// Drags One until it is over the top of Five, without letting go.
async function dragOneOntoFive(page) {
  const one = cardTitled(page, 'One');
  await one.hover();
  await page.mouse.down();
  const five = await cardTitled(page, 'Five').boundingBox();
  await page.mouse.move(five.x + 40, five.y - 40, { steps: 4 });
  await page.mouse.move(five.x + 40, five.y + 5, { steps: 4 });
  await expect(one).toHaveAttribute('data-dragging', '');
  await expect(titles(page, 'To do')).toHaveText([/Two/, /Three/]);
  await expect(titles(page, 'Done')).toHaveText([/Four/, /One/, /Five/]);
}

test('a dragged card leaves its place and lands where its outline stands', async ({ page }) => {
  await dragOneOntoFive(page);
  const saved = moveSaved(page);
  await page.mouse.up();
  expect((await saved).ok()).toBe(true);
  await expect(page.locator('[data-dragging]')).toHaveCount(0);
  await page.reload();
  await expect(titles(page, 'Done')).toHaveText([/Four/, /One/, /Five/]);
});

test('a card dropped off the board goes back and saves nothing', async ({ page }) => {
  const writes = [];
  page.on('request', r => r.method() === 'PATCH' && writes.push(r.url()));
  await dragOneOntoFive(page);
  await page.mouse.move(200, 100, { steps: 4 });
  await page.mouse.up();
  await expect(titles(page, 'To do')).toHaveText([/One/, /Two/, /Three/]);
  await expect(page.locator('[data-dragging]')).toHaveCount(0);
  expect(writes).toEqual([]);
});
