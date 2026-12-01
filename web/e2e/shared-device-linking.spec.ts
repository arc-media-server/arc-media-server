import { createHash, generateKeyPairSync, randomBytes, sign, type KeyObject } from 'node:crypto';
import { expect, test, type APIRequestContext, type Page } from '@playwright/test';

const fixture = 'http://127.0.0.1:18200/v1/pairings';
const origin = 'https://arc.example.test';
const password = 'Pairing-fixture-password';
const base = '/api/v1/auth/link/shared';
const code = 'ABCD2345';

test.beforeEach(async ({ page }) => {
  expect((await fetch('http://127.0.0.1:18200/reset', { method: 'POST' })).ok).toBeTruthy();
  expect((await page.request.post('/api/v1/auth/setup', { data: { name: 'Owner', password, local_bypass: false } })).status()).toBe(201);
  expect((await page.request.patch('/api/v1/settings', { data: { public_url: origin, remote_access: true, upnp: false } })).status()).toBe(200);
});

async function television() {
  const { privateKey, publicKey } = generateKeyPairSync('ec', { namedCurve: 'prime256v1' });
  const jwk = publicKey.export({ format: 'jwk' });
  const raw = Buffer.concat([Buffer.of(4), Buffer.from(jwk.x!, 'base64url'), Buffer.from(jwk.y!, 'base64url')]);
  const verification = createHash('sha256').update('arc-device-verification-v1\n').update(raw).digest('hex').slice(0, 12);
  const requestId = randomBytes(32).toString('hex');
  const seeded = await fetch(fixture + '/fixture', {
    method: 'POST', body: JSON.stringify({ code, request_id: requestId, device: 'Family TV', public_key: raw.toString('hex') }),
  });
  expect(seeded.status).toBe(201);

  return {
    verification,
    async claim(request: APIRequestContext) {
      const handedOff = await fetch(fixture + '/fixture-offer', { method: 'POST', body: JSON.stringify({ code }) });
      expect(handedOff.status).toBe(200);
      const { offer_id, origin: destination } = await handedOff.json();
      expect(destination).toBe(origin);
      const response = await request.post(base + '/challenge', { data: { offer_id } });
      expect(response.status()).toBe(200);
      const { challenge } = await response.json();
      const payload = Buffer.from(['arc-device-claim-v1', destination, requestId, offer_id, challenge].join('\n'));
      const attempt = (key: KeyObject) => request.post(base + '/claim', {
        data: { offer_id, signature: sign('sha256', payload, key).toString('hex') },
      });
      const impostor = generateKeyPairSync('ec', { namedCurve: 'prime256v1' });
      expect((await attempt(impostor.privateKey)).status()).toBe(403);
      const claims = await Promise.all([attempt(privateKey), attempt(privateKey)]);
      expect(claims.map(claim => claim.status()).sort()).toEqual([200, 404]);
      const issued = claims.find(claim => claim.ok())!;
      return { Authorization: `Bearer ${(await issued.json()).token}` };
    },
  };
}

async function startApproval(page: Page) {
  await page.getByRole('textbox', { name: 'Code', exact: true }).fill(code);
  await page.getByRole('button', { name: 'Find TV', exact: true }).click();
  await expect(page.getByText('Confirm Family TV')).toBeVisible();
}

test('owner approves a remote TV for one existing PIN-protected household profile', async ({ page, request }) => {
  const created = await page.request.post('/api/v1/profiles', { data: { name: 'Alex', pin: '1234' } });
  expect(created.status()).toBe(201);
  const { id } = await created.json();
  const tv = await television();
  await page.goto('/link');
  await startApproval(page);
  await expect(page.getByRole('button', { name: 'Link', exact: true })).toBeDisabled();
  await page.getByRole('combobox', { name: /Allow this TV to use/ }).selectOption(id);
  const verificationEntry = page.getByRole('textbox', { name: 'TV verification code' });
  await verificationEntry.fill('111111111111');
  await page.getByRole('button', { name: 'Link', exact: true }).click();
  await expect(page.getByRole('alert')).toHaveText(/verification code does not match/);
  await verificationEntry.fill(tv.verification);
  await page.getByRole('button', { name: 'Link', exact: true }).click();
  await expect(page.getByText('Family TV is approved')).toBeVisible();
  const headers = await tv.claim(request);
  const status = await (await request.get('/api/v1/auth/status', { headers })).json();
  expect(status.profile).toBeNull();
  expect(status.profiles.map((profile: { id: string }) => profile.id)).toEqual([id]);
  expect((await request.get('/api/v1/libraries', { headers })).status()).toBe(401);
  expect((await request.post('/api/v1/auth/profile', { headers, data: { id, pin: '1234' } })).status()).toBe(200);
});

test('friend accepts an invite in the browser and links a TV to their own profile', async ({ page, request }) => {
  const created = await page.request.post('/api/v1/profiles', { data: { name: 'A friend', friend: true } });
  expect(created.status()).toBe(201);
  const { id, invite_token } = await created.json();
  const tv = await television();
  await page.goto(`/invite/${invite_token}`);
  await page.locator('input[name=password]').fill(password);
  await page.getByRole('button', { name: 'Link a TV', exact: true }).click();
  await expect(page).toHaveURL(/\/link$/);
  await startApproval(page);
  await expect(page.getByText('This TV can use only your profile, A friend.')).toBeVisible();
  await expect(page.getByRole('combobox', { name: /Allow this TV to use/ })).toHaveCount(0);
  await page.getByRole('textbox', { name: 'TV verification code' }).fill(tv.verification);
  await page.getByRole('button', { name: 'Link', exact: true }).click();
  await expect(page.getByText('Family TV is approved')).toBeVisible();
  const headers = await tv.claim(request);
  const status = await (await request.get('/api/v1/auth/status', { headers })).json();
  expect(status.profile.id).toBe(id);
  expect(status.profiles).toEqual([]);
});
