import { test, expect } from '@playwright/test';
import fs from 'node:fs';

const fixtures = () => JSON.parse(fs.readFileSync('.cache/fixtures.json', 'utf8'));

test('repository select supports keyboard selection and escape', async ({ page }) => {
  await page.goto('/repos/new');
  const trigger = page.locator('#repo-gitignore-btn');
  await trigger.focus();
  await page.keyboard.press('ArrowDown');
  const list = page.getByRole('listbox', { name: 'gitignore' });
  await expect(list).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Enter');
  await expect(trigger).toBeFocused();
  await expect(page.locator('#repo-gitignore')).not.toHaveValue('');
  await page.keyboard.press('ArrowDown');
  await expect(list).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(trigger).toBeFocused();
  await expect(list).toBeHidden();
});

test('milestone tabs respond to arrow and Home keys', async ({ page }) => {
  await page.goto(`${fixtures().milestoneRepo}/milestones`);
  const open = page.getByRole('tab', { name: /^Open/ });
  const closed = page.getByRole('tab', { name: /^Closed/ });
  await open.focus();
  await page.keyboard.press('ArrowRight');
  await expect(closed).toBeFocused();
  await expect(closed).toHaveAttribute('aria-selected', 'true');
  await page.keyboard.press('Home');
  await expect(open).toBeFocused();
  await expect(open).toHaveAttribute('aria-selected', 'true');
});

test('wiki pages can be reordered using keyboard', async ({ page }) => {
  const f = fixtures();
  await page.goto(`${f.ownRepo}/wiki/${f.wiki}`);
  await page.getByRole('button', { name: 'Reorder pages' }).click();
  const items = page.locator('#wiki-page-list li[data-slug]');
  const before = await items.evaluateAll(els => els.map(e => e.dataset.slug));
  const button = page.getByRole('button', { name: `Move ${before[1]} up` });
  await button.focus();
  await page.keyboard.press('Enter');
  await expect.poll(() => items.evaluateAll(els => els.map(e => e.dataset.slug))).toEqual([before[1], before[0], ...before.slice(2)]);
  await expect(button).toBeFocused();
});

test('a card moves to another column and back using its menu', async ({ page, context }) => {
  const { ownRepo } = fixtures();
  await page.goto(`${ownRepo}/projects`);
  const csrf = (await context.cookies()).find(c => c.name === 'csrf_token')?.value ?? '';
  const post = async (path, data) => {
    const res = await page.request.post(`/api/repos${ownRepo}/projects${path}`, { headers: { 'X-CSRF-Token': csrf }, data });
    expect(res.ok(), await res.text()).toBe(true);
    return res.json();
  };
  const project = await post('', { name: 'a11y card moves' });
  const todo = await post(`/${project.id}/columns`, { name: 'To do' });
  await post(`/${project.id}/columns`, { name: 'Done' });
  await post(`/${project.id}/cards`, { column_id: todo.id, title: 'Move me' });

  await page.goto(`${ownRepo}/projects/${project.id}`);
  const column = name => page.getByRole('region', { name });
  const trigger = page.getByRole('button', { name: 'Card actions' });
  const targets = page.getByRole('group', { name: 'Move to column' }).getByRole('menuitem');
  for (const [from, to] of [['To do', 'Done'], ['Done', 'To do']]) {
    await expect(column(from).locator('[data-card-id]')).toHaveCount(1);
    await trigger.press('Enter');
    await expect(targets).toHaveText([to]);
    const saved = page.waitForResponse(r => r.request().method() === 'PATCH');
    await targets.press('Enter');
    expect((await saved).ok()).toBe(true);
    await expect(column(to).locator('[data-card-id]')).toHaveCount(1);
    await expect(trigger).toBeFocused();
  }
  await page.reload();
  await expect(column('To do').locator('[data-card-id]')).toHaveCount(1);
});
