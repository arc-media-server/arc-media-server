import { test, expect, type Page } from '@playwright/test';
import type { Item, Library } from '../src/lib/api';
type Fixtures = { movies: string; shows: string; empty: string; playback: string };
const password = 'Arc-browser-test-123';
let media: Fixtures;

test.beforeEach(async ({ page }) => {
  const r = await fetch('http://127.0.0.1:18200/reset', { method: 'POST' });
  if (!r.ok) throw new Error(await r.text());
  media = await r.json();
  await page.context().route('**/*', route => { const u = new URL(route.request().url()); return u.hostname === '127.0.0.1' || u.protocol === 'data:' ? route.continue() : route.abort(); });
  await setup(page);
});
async function seed(page: Page, shows = false) {
  const r = await page.request.post('/api/libraries', { data: { name: shows ? 'Audit TV' : 'Audit Movies', kind: shows ? 'shows' : 'movies', paths: [shows ? media.shows : media.movies] } });
  expect(r.ok()).toBe(true); const lib: Library = await r.json();
  await expect.poll(async () => (await (await page.request.get('/api/libraries/' + lib.id + '/scan')).json()).running, { timeout: 30000 }).toBe(false);
  const items: Item[] = (await (await page.request.get('/api/items?library_id=' + lib.id)).json()).items;
  return { lib, item: items.find((i: Item) => i.title === (shows ? 'Arc Show' : 'Arc Movie'))!, items };
}
async function setup(page: Page) {
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Choose a database', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Continue', exact: true }).click();
  await page.getByLabel('Your name', { exact: true }).fill('Admin');
  await page.getByLabel('Password', { exact: true }).fill(password);
  await page.getByLabel('Password again', { exact: true }).fill(password);
  await page.getByRole('switch', { name: 'Skip the password at home' }).uncheck();
  await page.getByRole('button', { name: 'Continue', exact: true }).click();
  await page.getByRole('textbox', { name: /^TMDB API key/ }).fill('fixture-key-not-a-secret');
  await page.getByRole('button', { name: 'Finish', exact: true }).click();
  await expect(page.getByRole('dialog', { name: 'Add a Library', exact: true })).toBeVisible();
  await page.getByRole('dialog').getByRole('button', { name: 'Cancel', exact: true }).last().click();
  await expect(page.getByRole('heading', { name: 'Libraries', exact: true })).toBeVisible();
}

test('Home cards keep per-title actions without bulk selection and libraries still support it', async ({ page, browser }, info) => {
  const { item, lib } = await seed(page);
  await page.goto('/');
  const card = page.locator('[data-item="' + item.id + '"]').filter({ visible: true }).first();
  await card.hover();
  const play = card.getByRole('button', { name: 'Play ' + item.title, exact: true });
  const edit = card.getByRole('button', { name: 'Edit ' + item.title, exact: true });
  const triangleBounds = () => play.evaluate(button => {
    const { x, y } = button.getBoundingClientRect();
    const icon = button.querySelector('svg')!.getBoundingClientRect();
    return [icon.x - x, icon.y - y, icon.width, icon.height].map(n => Math.round(n * 100) / 100);
  });
  const initialTriangle = await triangleBounds();
  await play.hover();
  await expect(play).toHaveCSS('color', 'rgb(0, 0, 0)');
  await expect(play).toHaveCSS('background-color', 'rgb(255, 255, 255)');
  await expect(play).toHaveCSS('box-shadow', /0px 4px 22px 4px/);
  expect(await triangleBounds()).toEqual(initialTriangle);
  await page.mouse.move(0, 0);
  await edit.focus();
  await edit.press('Shift+Tab');
  await expect(play).toBeFocused();
  await expect(play).toHaveCSS('color', 'rgb(0, 0, 0)');
  await expect(play).toHaveCSS('outline-width', '1px');
  expect(await triangleBounds()).toEqual(initialTriangle);
  await edit.click();
  await expect(page.getByRole('dialog', { name: 'Edit', exact: true })).toBeVisible();
  await page.getByRole('dialog').getByRole('button', { name: 'Cancel', exact: true }).click();
  await card.getByRole('button', { name: 'More for ' + item.title, exact: true }).click();
  await expect(page.getByRole('menuitem', { name: /mark as watched/i })).toBeVisible();
  await expect(page.getByRole('menu')).toHaveCSS('min-width', '208px');
  await expect(page.getByRole('menu')).toHaveCSS('max-width', '224px');
  await page.keyboard.press('Escape');
  for (const style of ['poster', 'thumb', 'arc']) {
    expect((await page.request.patch('/api/me/prefs', { data: { home: [{ id: `recent:${lib.id}`, style }] } })).ok()).toBe(true);
    await page.reload();
    await card.hover();
    await expect(card.getByRole('button', { name: 'Play ' + item.title, exact: true })).toBeVisible();
    await expect(card.getByRole('button', { name: 'More for ' + item.title, exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: /^Select / })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Stop choosing', exact: true })).toHaveCount(0);
  }
  // Bulk actions remain available in the library rather than a partial Home row.
  await page.goto(`/library/${lib.id}`);
  const libraryCard = page.locator('[data-item="' + item.id + '"]').first();
  await libraryCard.hover();
  await libraryCard.getByRole('button', { name: 'Select ' + item.title, exact: true }).click();
  await expect(page.getByText('1 selected', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Watched', exact: true }).click();
  await expect.poll(async () => (await (await page.request.get('/api/items/' + item.id)).json()).user_data.played).toBe(true);
  await page.getByRole('button', { name: 'Stop choosing', exact: true }).click();
  await page.goto('/');
  await page.setViewportSize({ width: 390, height: 844 });
  const touch = await browser.newContext({ storageState: await page.context().storageState(), viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
  const phone = await touch.newPage();
  await phone.goto('http://127.0.0.1:18199/');
  const phoneCard = phone.locator('[data-item="' + item.id + '"]').filter({ visible: true }).first();
  await expect(phoneCard.getByRole('button', { name: 'More for ' + item.title, exact: true })).toBeVisible();
  await expect(phone.getByRole('button', { name: /^Select / })).toHaveCount(0);
  await phone.screenshot({ path: info.outputPath('home-actions-phone.png'), fullPage: true });
  const viewer = await (await phone.request.post('/api/profiles', { data: { name: 'Viewer' } })).json();
  await phone.request.post('/api/auth/profile', { data: { id: viewer.id } });
  await phone.reload();
  await expect(phoneCard.getByRole('button', { name: 'Edit ' + item.title, exact: true })).toHaveCount(0);
  await expect(phoneCard.getByRole('button', { name: 'Select ' + item.title, exact: true })).toHaveCount(0);
  await expect(phoneCard.getByRole('button', { name: 'More for ' + item.title, exact: true })).toBeVisible();
  await touch.close();
});

test('Continue Watching puts Edit and Remove in the top-right menu', async ({ page }, info) => {
  const { item, lib } = await seed(page);
  expect((await page.request.put(`/api/items/${item.id}/progress`, { data: { position_ms: 70000, duration_ms: 120000, state: 'stopped' } })).ok()).toBeTruthy();
  const row = page.getByRole('region', { name: 'Continue Watching' }).or(page.locator('section').filter({ has: page.getByRole('heading', { name: 'Continue Watching', exact: true }) })).first();
  const card = row.locator('[data-item="' + item.id + '"]').or(row.locator('.group').filter({ hasText: item.title })).first();
  const more = card.getByRole('button', { name: 'More for ' + item.title, exact: true });
  const checkControls = async () => {
    await card.hover();
    await expect(card.locator('svg.lucide-play')).toHaveCount(1);
    await expect(card.getByRole('button', { name: 'Edit ' + item.title, exact: true })).toHaveCount(0);
    await expect(more).toHaveCount(1);
    const bounds = (await card.boundingBox())!;
    const menu = (await more.boundingBox())!;
    expect(Math.abs(menu.y - bounds.y)).toBeLessThan(16);
    expect(Math.abs(bounds.x + bounds.width - (menu.x + menu.width))).toBeLessThan(16);
    await more.click();
    await page.getByRole('menuitem', { name: 'Edit…', exact: true }).click();
    const editor = page.getByRole('dialog', { name: 'Edit', exact: true });
    await expect(editor).toBeVisible();
    await editor.getByRole('button', { name: 'Cancel', exact: true }).click();
  };
  for (const style of ['poster', 'thumb', 'arc']) {
    expect((await page.request.patch('/api/me/prefs', { data: { home: [{ id: 'continue', style }] } })).ok()).toBeTruthy();
    await page.goto('/');
    await checkControls();
  }
  await page.screenshot({ path: info.outputPath('continue-backdrop.png') });
  await page.goto(`/library/${lib.id}?view=recommended`);
  await checkControls();
  await more.click();
  await page.getByRole('menuitem', { name: 'Remove from Continue Watching', exact: true }).click();
  await expect.poll(async () => (await (await page.request.get('/api/home/continue')).json()).some((i: Item) => i.id === item.id)).toBe(false);
});
