import { test, expect } from '@playwright/test';

for (const width of [1280, 390]) test(`public server URL saves, rejects invalid origins and clears at ${width}`, async ({ page }, info) => {
  const reset = await fetch('http://127.0.0.1:18200/reset', { method: 'POST' });
  expect(reset.ok).toBeTruthy();
  const errors: string[] = [];
  page.on('pageerror', e => errors.push(e.message));
  await page.context().route('**/*', route => {
    const u = new URL(route.request().url());
    return u.hostname === '127.0.0.1' || u.protocol === 'data:' ? route.continue() : route.abort();
  });
  expect((await page.request.post('/api/auth/setup', { data: { name: 'Admin', password: 'Arc-public-url-fixture-123', local_bypass: false } })).ok()).toBeTruthy();
  expect((await page.request.patch('/api/settings', { data: { remote_access: false, upnp: true } })).ok()).toBeTruthy();
  await page.setViewportSize({ width, height: 900 });
  await page.goto('/settings?section=access');
  const input = page.getByRole('textbox', { name: 'Public server URL', exact: true });
  await input.fill('https://ARC.example.com:443/');
  const form = input.locator('..');
  await form.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(input).toHaveValue('https://arc.example.com');
  const router = page.getByRole('switch', { name: 'Open the port with UPnP', exact: true });
  await expect(router).toBeChecked();
  await router.click();
  await expect(router).not.toBeChecked();
  const remote = page.getByRole('switch', { name: 'Remote access', exact: true });
  await remote.click();
  await expect(remote).toBeChecked();
  await expect(page.getByText('https://arc.example.com', { exact: true })).toBeVisible();
  await expect(page.getByRole('switch', { name: 'Open the port with UPnP', exact: true })).not.toBeChecked();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await expect(page.getByText(/Your public URL uses HTTPS/)).toBeVisible();
  await page.screenshot({ path: info.outputPath('public-server-url.png'), fullPage: true });
  await page.reload();
  await expect(input).toHaveValue('https://arc.example.com');
  await input.fill('https://arc.example.com/arc');
  await form.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByRole('alert').filter({ hasText: 'public server URL must' }).first()).toBeVisible();
  expect((await (await page.request.get('/api/settings')).json()).public_url).toBe('https://arc.example.com');
  await input.fill('');
  await form.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(input).toHaveValue('');
  await expect(page.getByText('http://203.0.113.8:8099', { exact: true })).toBeVisible();
  const settings = await (await page.request.get('/api/settings')).json();
  expect(settings.public_url).toBe('');
  expect(settings.upnp).toBe(false);
  expect(errors).toEqual([]);
});

test('friend invite shows shared libraries and checks the address before sending', async ({ page }) => {
  const reset = await fetch('http://127.0.0.1:18200/reset', { method: 'POST' });
  expect(reset.ok).toBeTruthy();
  const media = await reset.json();
  expect((await page.request.post('/api/auth/setup', { data: { name: 'Admin', password: 'Arc-invite-fixture-123', local_bypass: false } })).ok()).toBeTruthy();
  expect((await page.request.patch('/api/settings', { data: { public_url: 'https://arc.example.com', remote_access: true, upnp: false } })).ok()).toBeTruthy();
  for (const [name, kind, path] of [['Films', 'movies', media.movies], ['Private TV', 'shows', media.shows]]) {
    expect((await page.request.post('/api/libraries', { data: { name, kind, paths: [path] } })).ok()).toBeTruthy();
  }
  let checks = 0;
  await page.route('**/api/remote/check', route => route.fulfill({ json: { reachable: ++checks > 1 } }));
  await page.setViewportSize({ width: 390, height: 900 });
  await page.goto('/settings?section=access');
  await page.getByRole('link', { name: 'Invite a friend', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Invite a friend', exact: true });
  await dialog.getByRole('textbox', { name: 'Name', exact: true }).fill('Reviewer');
  await expect(dialog.getByText('Private TV', { exact: true })).toBeHidden();
  await dialog.getByRole('switch').click();
  await dialog.getByRole('checkbox', { name: 'Private TV', exact: true }).uncheck();
  await dialog.getByRole('button', { name: 'Save', exact: true }).click();

  const invite = page.getByRole('dialog', { name: 'Invite Reviewer', exact: true });
  const link = invite.getByRole('textbox', { name: 'Invite Link', exact: true });
  await expect(invite.getByText('Shared libraries', { exact: true })).toBeVisible();
  await expect(invite.getByText('Films', { exact: true })).toBeVisible();
  await expect(invite.getByText('Private TV', { exact: true })).toHaveCount(0);
  await expect(link).toHaveValue(/^https:\/\/arc\.example\.com\/invite\/[^/]+$/);
  expect(checks).toBe(0);
  const check = invite.getByRole('button', { name: 'Check address', exact: true });
  await check.click();
  await expect(invite.getByRole('status')).toContainText('Check DNS, port forwarding or your reverse proxy');
  await expect(invite.getByRole('button', { name: 'Copy', exact: true })).toBeEnabled();
  await check.click();
  await expect(invite.getByRole('status')).toContainText('Test it from outside your network');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  const original = new URL(await link.inputValue());
  await invite.getByRole('button', { name: 'Done', exact: true }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page).toHaveURL(/\/profiles$/);

  expect((await page.request.patch('/api/settings', { data: { public_url: '' } })).ok()).toBeTruthy();
  await page.getByRole('button', { name: 'Invite Link', exact: true }).click();
  await expect(link).toHaveValue(/^http:\/\/203\.0\.113\.8:8099\/invite\/[^/]+$/);
  expect(new URL(await link.inputValue()).pathname).not.toBe(original.pathname);
  await expect(invite.getByText('Films', { exact: true })).toBeVisible();
  await invite.getByRole('button', { name: 'Done', exact: true }).click();

  expect((await page.request.patch('/api/settings', { data: { remote_access: false } })).ok()).toBeTruthy();
  await page.getByRole('button', { name: 'Invite Link', exact: true }).click();
  await expect(link).toHaveValue(/^http:\/\/127\.0\.0\.1:18199\/invite\/[^/]+$/);
  await expect(invite.getByText(/This link uses a private network address/)).toBeVisible();
  await expect(invite.getByRole('button', { name: 'Check address', exact: true })).toHaveCount(0);
});
