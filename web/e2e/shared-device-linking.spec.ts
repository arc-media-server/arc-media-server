import { createHash, generateKeyPairSync, randomBytes, sign, type KeyObject } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { expect, test, type APIRequestContext, type Page } from '@playwright/test';

const fixture = 'http://127.0.0.1:18200/v1/pairings';
const origin = 'https://arc.example.test';
const password = 'Pairing-fixture-password';
const base = '/api/v1/auth/link/shared';
const legacyCode = 'ABCD2345';

test.beforeEach(async ({ page }) => {
  expect((await fetch('http://127.0.0.1:18200/reset', { method: 'POST' })).ok).toBeTruthy();
  expect((await page.request.post('/api/v1/auth/setup', { data: { name: 'Owner', password, local_bypass: false } })).status()).toBe(201);
  expect((await page.request.patch('/api/v1/settings', { data: { public_url: origin, remote_access: true, upnp: false } })).status()).toBe(200);
});

async function television(numeric = false) {
  const { privateKey, publicKey } = generateKeyPairSync('ec', { namedCurve: 'prime256v1' });
  const jwk = publicKey.export({ format: 'jwk' });
  const raw = Buffer.concat([Buffer.of(4), Buffer.from(jwk.x!, 'base64url'), Buffer.from(jwk.y!, 'base64url')]);
  const verification = createHash('sha256').update('arc-device-verification-v1\n').update(raw).digest('hex').slice(0, 12);
  const code = numeric ? String(Number.parseInt(verification, 16) % 100_000_000).padStart(8, '0') : legacyCode;
  const requestId = randomBytes(32).toString('hex');
  const seeded = await fetch(fixture + '/fixture', {
    method: 'POST', body: JSON.stringify({ code, request_id: requestId, device: 'Family TV', public_key: raw.toString('hex') }),
  });
  expect(seeded.status).toBe(201);

  return {
    code, verification,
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
      const claimed = await issued.json();
      expect(claimed.server_id).toEqual(expect.any(String));
      expect(claimed.server_id).not.toBe('');
      expect(claimed.local_proxy_ip).toBeUndefined();
      expect(claimed.lan_tls_pin).toMatch(/^[a-f0-9]{64}$/);
      expect(claimed.lan_tls_port).toBe(18199);
      return { Authorization: `Bearer ${claimed.token}` };
    },
  };
}

async function startApproval(page: Page, code = legacyCode) {
  await page.getByRole('textbox', { name: 'Code', exact: true }).fill(code);
  await page.getByRole('button', { name: 'Find TV', exact: true }).click();
  await expect(page.getByText('Confirm Family TV')).toBeVisible();
}

test('owner approves a remote TV for the household profile picker', async ({ page, request }) => {
  const created = await page.request.post('/api/v1/profiles', { data: { name: 'Alex', pin: '1234' } });
  expect(created.status()).toBe(201);
  const { id } = await created.json();
  const tv = await television();
  await page.goto('/link');
  await startApproval(page);
  await expect(page.getByRole('button', { name: 'Link', exact: true })).toBeDisabled();
  await expect(page.getByRole('combobox')).toHaveCount(0);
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
  expect(status.password_session).toBe(true);
  expect(status.profiles.map((profile: { name: string }) => profile.name).sort()).toEqual(['Alex', 'Owner']);
  expect((await request.get('/api/v1/libraries', { headers })).status()).toBe(401);
  expect((await request.post('/api/v1/auth/profile', { headers, data: { id, pin: '1234' } })).status()).toBe(200);
});

test('eight digits approve a TV without asking for a second code', async ({ page, request }) => {
  const tv = await television(true);
  await page.goto('/link');
  await startApproval(page, tv.code.slice(0, 4) + '-' + tv.code.slice(4));
  await expect(page.getByRole('textbox', { name: 'TV verification code' })).toHaveCount(0);
  expect((await fetch(fixture + '/fixture-offer', { method: 'POST', body: JSON.stringify({ code: tv.code }) })).status).toBe(404);
  await page.getByRole('button', { name: 'Link', exact: true }).click();
  await expect(page.getByText('Family TV is approved')).toBeVisible();
  const headers = await tv.claim(request);
  const status = await (await request.get('/api/v1/auth/status', { headers })).json();
  expect(status.profile).toBeNull();
  expect(status.password_session).toBe(true);
});

test('friend accepts an invite in the browser and links a TV to their own profile', async ({ page, request }) => {
  const created = await page.request.post('/api/v1/profiles', { data: { name: 'A friend', friend: true } });
  expect(created.status()).toBe(201);
  const { id, invite_token } = await created.json();
  const tv = await television();
  await page.goto(`/invite/${invite_token}`);
  await page.locator('input[name=password]').fill(password);
  await page.getByRole('button', { name: 'Accept invite', exact: true }).click();
  await page.getByRole('link', { name: 'Link a TV', exact: true }).click();
  await expect(page).toHaveURL(/\/link$/);
  await startApproval(page);
  await expect(page.getByText('This TV can use only your profile, A friend.')).toBeVisible();
  await expect(page.getByRole('combobox')).toHaveCount(0);
  await page.getByRole('textbox', { name: 'TV verification code' }).fill(tv.verification);
  await page.getByRole('button', { name: 'Link', exact: true }).click();
  await expect(page.getByText('Family TV is approved')).toBeVisible();
  const headers = await tv.claim(request);
  const status = await (await request.get('/api/v1/auth/status', { headers })).json();
  expect(status.profile.id).toBe(id);
  expect(status.profiles).toEqual([]);
});

test('scanning a numeric TV QR keeps its verification and waits for explicit approval', async ({ page }) => {
  const code = '47296462';
  // The QR fixture contains the verification fingerprint of the standard P-256 generator point.
  const publicKey = '046b17d1f2e12c4247f8bce6e563a440f277037d812deb33a0f4a13945d898c296' +
    '4fe342e2fe1a7f9b8ee7eb4a7c0f9e162bce33576b315ececbb6406837bf51f5';
  const seeded = await fetch(fixture + '/fixture', {
    method: 'POST', body: JSON.stringify({ code, request_id: randomBytes(32).toString('hex'), device: 'Family TV', public_key: publicKey }),
  });
  expect(seeded.status).toBe(201);
  const png = readFileSync(new URL('./fixtures/tv-link-qr.png', import.meta.url)).toString('base64');
  await page.addInitScript((source) => {
    Object.defineProperty(navigator.mediaDevices, 'getUserMedia', { value: async () => {
      const image = new Image();
      image.src = 'data:image/png;base64,' + source;
      await image.decode();
      const canvas = document.createElement('canvas');
      canvas.width = image.width;
      canvas.height = image.height;
      const context = canvas.getContext('2d')!;
      const stream = canvas.captureStream(12);
      const track = stream.getVideoTracks()[0];
      const redraw = setInterval(() => {
        if (track.readyState === 'ended') clearInterval(redraw);
        else context.drawImage(image, 0, 0);
      }, 80);
      return stream;
    } });
  }, png);
  await page.goto('/link');
  await page.getByRole('button', { name: 'Scan TV QR code' }).click();
  await expect(page.getByText('Confirm Family TV')).toBeVisible();
  await expect(page.getByRole('textbox', { name: 'Code', exact: true })).toHaveValue(code);
  await expect(page.getByRole('textbox', { name: 'TV verification code' })).toHaveCount(0);
  await expect(page.locator('video')).toHaveCount(0);
  expect((await fetch(fixture + '/fixture-offer', { method: 'POST', body: JSON.stringify({ code }) })).status).toBe(404);
  const approval = page.waitForRequest(req => req.url().includes('/auth/link/shared/approve'));
  await page.getByRole('button', { name: 'Link', exact: true }).click();
  expect((await approval).postDataJSON().verification).toBe('B8381D2EF6CE');
  await expect(page.getByText('Family TV is approved')).toBeVisible();
});
