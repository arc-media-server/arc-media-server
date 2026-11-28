import { test, expect } from '@playwright/test';

test('dashboard distinguishes download conversion from bytes sent this request', async ({ page }) => {
  expect((await fetch('http://127.0.0.1:18200/reset', { method: 'POST' })).ok).toBe(true);
  expect((await page.request.post('/api/auth/setup', {
    data: { name: 'Admin', password: 'Arc-download-dashboard-fixture', local_bypass: false },
  })).ok()).toBe(true);

  let active = true;
  await page.route('**/api/download-activity', route => route.fulfill({ json: active ? [
    {
      id: 'fixture-conversion', item: { id: 'movie', kind: 'movie', title: 'Fixture Movie' },
      profile: { name: 'Alice', color: 'blue' }, device: 'Arc Android', quality: '720p',
      state: 'converting', progress_percent: 42,
    },
    {
      id: 'fixture-transfer', item: { id: 'episode', kind: 'episode', title: 'Pilot', parent_id: 'series',
        series_title: 'Fixture Series', season_number: 1, episode_number: 1 },
      profile: { name: 'Sam', color: 'teal' }, device: 'Arc iPhone',
      state: 'transferring', sent_bytes: 100_000_000, transfer_bytes: 500_000_000,
    },
  ] : [] }));

  await page.goto('/dashboard');
  const downloads = page.getByRole('region', { name: /Active downloads/ });
  await expect(downloads.getByRole('link', { name: 'Fixture Movie' })).toBeVisible();
  await expect(downloads.getByText('Alice')).toBeVisible();
  await expect(downloads.getByText('Arc Android')).toBeVisible();
  await expect(downloads.getByText('720p')).toBeVisible();
  await expect(downloads.getByText('42%')).toBeVisible();
  await expect(downloads.getByText('S1 · E1 · Pilot')).toBeVisible();
  await expect(downloads.getByText('100 MB of 500 MB sent this request')).toBeVisible();
  await expect(downloads.getByRole('progressbar', { name: 'Sending to device' })).toHaveAttribute('aria-valuenow', '20');

  active = false;
  await expect(downloads.getByText('No downloads are being prepared or transferred.')).toBeVisible();
});
