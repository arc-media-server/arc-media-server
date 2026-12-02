import { devices, expect, test } from '@playwright/test';

test('a friend joins from an Android phone browser and opens Home', async ({ page, browser }) => {
  const reset = await fetch('http://127.0.0.1:18200/reset', { method: 'POST' });
  expect(reset.ok).toBeTruthy();
  const media = await reset.json();
  expect((await page.request.post('/api/auth/setup', {
    data: { name: 'Host', password: 'Arc-household-fixture-123', local_bypass: false },
  })).ok()).toBeTruthy();
  expect((await page.request.patch('/api/settings', { data: { server_name: 'Saturday Cinema' } })).ok()).toBeTruthy();
  const films = await page.request.post('/api/libraries', { data: { name: 'Shared Films', kind: 'movies', paths: [media.movies] } });
  expect(films.ok()).toBeTruthy();
  const libraryID = (await films.json()).id;
  expect((await page.request.post('/api/libraries', { data: { name: 'Private TV', kind: 'shows', paths: [media.shows] } })).ok()).toBeTruthy();
  const invite = await page.request.post('/api/profiles', {
    data: { name: 'Jamie', color: 'blue', friend: true, library_ids: [libraryID] },
  });
  expect(invite.ok()).toBeTruthy();
  const { id, invite_token: original } = await invite.json();
  const path = (token: string) => 'http://127.0.0.1:18199/invite/' + token;

  const phone = await browser.newContext({ ...devices['Pixel 7'], storageState: { cookies: [], origins: [] } });
  try {
    const guest = await phone.newPage();
    await guest.goto(path(original));
    await expect(guest.getByRole('heading', { name: 'Welcome, Jamie' })).toBeVisible();
    await expect(guest.getByText('You’re invited to join Saturday Cinema.')).toBeVisible();
    const accept = guest.getByRole('button', { name: 'Accept invite' });
    const password = guest.getByLabel('Password', { exact: true });
    await expect(accept).toBeDisabled();
    await password.fill('Arc-friend-fixture-123');
    const replaced = await page.request.post('/api/profiles/' + id + '/invite');
    expect(replaced.ok()).toBeTruthy();
    const { invite_token: fresh } = await replaced.json();
    await accept.click();
    await expect(guest.getByRole('heading', { name: 'This invite is no longer available' })).toBeVisible();
    await expect(guest.getByText(/ask the person who invited you for a fresh link/)).toBeVisible();
    await expect(guest.getByRole('link', { name: 'Sign In' })).toBeVisible();

    await guest.goto(path(fresh));
    await expect(guest.getByRole('heading', { name: 'Welcome, Jamie' })).toBeVisible();
    expect(await guest.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await password.fill('Arc-friend-fixture-123');
    await accept.click();
    await expect(guest.getByRole('heading', { name: 'You’re ready to watch' })).toBeVisible();
    await expect(guest.getByText('You’re signed in as Jamie.')).toBeVisible();
    await expect(guest).toHaveURL(/\/\?welcome=friend$/);
    await guest.getByRole('link', { name: 'Watch here' }).click();
    await expect(guest.getByRole('heading', { name: 'Home', exact: true })).toBeVisible();
    const status = await (await phone.request.get('http://127.0.0.1:18199/api/auth/status')).json();
    expect(status.friend).toBe(true);
    expect(status.profile.name).toBe('Jamie');
    const libraries = await (await phone.request.get('http://127.0.0.1:18199/api/libraries')).json();
    expect(libraries.map((library: { name: string }) => library.name)).toEqual(['Shared Films']);

    await guest.goto(path(fresh));
    await expect(guest.getByRole('heading', { name: 'This invite is no longer available' })).toBeVisible();
    await expect(guest.getByLabel('Password', { exact: true })).toHaveCount(0);
  } finally {
    await phone.close();
  }
});

test('the signed-in Android browser offers a package-targeted app link', async ({ page, browser }) => {
  expect((await fetch('http://127.0.0.1:18200/reset', { method: 'POST' })).ok).toBeTruthy();
  const origin = 'https://friend.arc.example';
  const phone = await browser.newContext({ ...devices['Pixel 7'], storageState: { cookies: [], origins: [] } });
  try {
    const guest = await phone.newPage();
    let prepared = 0;
    await guest.route(origin + '/**', async (route) => {
      const url = new URL(route.request().url());
      if (url.pathname === '/api/auth/status') {
        return route.fulfill({ json: { signed_in: true, friend: true, profile: { id: 'friend', name: 'Jamie' } } });
      }
      if (url.pathname === '/api/auth/friend-handoff') {
        expect(route.request().method()).toBe('POST');
        prepared++;
        return route.fulfill({ json: { code: 'A'.repeat(43), expires_in: 120 } });
      }
      if (url.pathname === '/api/invites/fixture') {
        return route.fulfill({ json: { name: 'Jamie', server_name: 'Saturday Cinema' } });
      }
      return route.fulfill({ response: await page.request.get('http://127.0.0.1:18199' + url.pathname) });
    });

    await guest.goto(origin + '/invite/fixture');
    await expect(guest.getByRole('button', { name: 'Accept invite' })).toBeVisible();
    await expect(guest.getByRole('link', { name: 'Open in Arc' })).toHaveCount(0);
    expect(prepared).toBe(0);

    await guest.goto(origin + '/?welcome=friend');
    await expect(guest.getByRole('link', { name: 'Watch here' })).toBeVisible();
    const handoff = guest.getByRole('link', { name: 'Open in Arc' });
    await expect(handoff).toBeVisible();
    const intent = new URL((await handoff.getAttribute('href'))!);
    expect(intent.protocol).toBe('intent:');
    expect(intent.hostname).toBe('friend-handoff');
    expect(intent.searchParams.get('server')).toBe(origin);
    expect(intent.searchParams.get('code')).toBe('A'.repeat(43));
    expect(intent.hash).toContain('scheme=arc;package=org.arcmediaserver.android;');
    expect(intent.hash).toContain(encodeURIComponent(origin + '/?welcome=friend&app=unavailable'));
    expect(prepared).toBe(1);

    await guest.goto(origin + '/?welcome=friend&app=unavailable');
    await expect(guest.getByText(/keep watching in this browser/)).toBeVisible();
    await expect(guest.getByRole('link', { name: 'Watch here' })).toBeVisible();
    expect(prepared).toBe(1);
  } finally {
    await phone.close();
  }
});
