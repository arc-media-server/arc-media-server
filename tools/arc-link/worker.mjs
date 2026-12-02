const alphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ";
const ttl = 300;
const tokenPattern = /^[a-f0-9]{64}$/;
const codePattern = /^(?:[2-9A-HJ-NP-Z]{8}|[0-9]{8})$/;
const encoder = new TextEncoder();

// Only these assets are served, and only on a staging Worker with the pilot enabled.
const pilotAssets = new Map([
  ["/pilot", "/index.html"],
  ["/pilot/", "/index.html"],
  ["/pilot/client.js", "/client.js"],
  ["/pilot/styles.css", "/styles.css"],
]);

const routes = new Map([
  ["/v1/pairings/start", ["START_LIMIT", start]],
  ["/v1/pairings/lookup", ["APPROVAL_LIMIT", lookup]],
  ["/v1/pairings/offer", ["APPROVAL_LIMIT", publish]],
  ["/v1/pairings/poll", ["POLL_LIMIT", poll]],
]);

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    const asset = pilotAssets.get(url.pathname);
    if (asset && !url.search && env.PILOT_ENABLED === "true" && request.method === "GET") {
      url.pathname = asset;
      const response = await env.PILOT_ASSETS.fetch(new Request(url));
      const headers = new Headers(response.headers);
      headers.set("Cache-Control", "no-store");
      headers.set("Referrer-Policy", "no-referrer");
      headers.set("X-Content-Type-Options", "nosniff");
      headers.set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self' https:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'");
      return new Response(response.body, { status: response.status, headers });
    }
    const route = routes.get(url.pathname);
    if (!route || url.search) return reply(404, { error: "route_not_found" });
    if (request.method !== "POST") return reply(405, { error: "method_not_allowed" }, { Allow: "POST" });

    try {
      const [limiter, handle] = route;
      const address = request.headers.get("CF-Connecting-IP") || "unknown";
      if (!(await env[limiter].limit({ key: address })).success) {
        return reply(429, { error: "rate_limited" }, { "Retry-After": "60" });
      }
      const body = await readJSON(request);
      if (!body) return invalid();
      return await handle(body, env.PAIRINGS, Math.floor(Date.now() / 1000), env.PILOT_ENABLED === "true");
    } catch {
      // Keep user-supplied values and database error details out of platform logs.
      console.error("Arc pairing request failed");
      return reply(503, { error: "unavailable" }, { "Retry-After": "10" });
    }
  },

  async scheduled(_event, env) {
    await env.PAIRINGS.prepare(
      "DELETE FROM pairings WHERE code IN (SELECT code FROM pairings WHERE expires_at <= ? ORDER BY expires_at LIMIT 25000)",
    ).bind(Math.floor(Date.now() / 1000)).run();
  },
};

function reply(status, value, headers = {}) {
  return Response.json(value, { status, headers: { "Cache-Control": "no-store", ...headers } });
}

function invalid() {
  return reply(400, { error: "invalid_request" });
}

function missing() {
  return reply(404, { error: "pairing_unavailable" });
}

async function readJSON(request) {
  if (request.headers.get("Content-Type")?.split(";")[0].trim().toLowerCase() !== "application/json") return null;
  const reader = request.body?.getReader();
  if (!reader) return null;
  const bytes = new Uint8Array(2048);
  let used = 0;
  try {
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      if (used + value.length > bytes.length) {
        await reader.cancel();
        return null;
      }
      bytes.set(value, used);
      used += value.length;
    }
    const value = JSON.parse(new TextDecoder("utf-8", { fatal: true }).decode(bytes.subarray(0, used)));
    return value && typeof value === "object" && !Array.isArray(value) ? value : null;
  } catch {
    return null;
  } finally {
    reader.releaseLock();
  }
}

function hex(bytes) {
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("");
}

function token() {
  return hex(crypto.getRandomValues(new Uint8Array(32)));
}

async function hash(value) {
  return hex(new Uint8Array(await crypto.subtle.digest("SHA-256", encoder.encode(value))));
}

function validToken(value) {
  return typeof value === "string" && tokenPattern.test(value);
}

function readCode(value) {
  if (typeof value !== "string" || !/^[a-zA-Z0-9 -]{8,12}$/.test(value)) return null;
  const code = value.replace(/[ -]/g, "").toUpperCase();
  return codePattern.test(code) ? code : null;
}

async function validPublicKey(value) {
  // Canonical uncompressed SEC1 P-256 public key, without JWK-supplied metadata.
  if (typeof value !== "string" || !/^04[a-f0-9]{128}$/.test(value)) return false;
  const bytes = Uint8Array.from(value.match(/../g), (byte) => Number.parseInt(byte, 16));
  try {
    await crypto.subtle.importKey("raw", bytes, { name: "ECDSA", namedCurve: "P-256" }, false, ["verify"]);
    return true;
  } catch {
    return false;
  }
}

function httpsOrigin(value) {
  if (typeof value !== "string" || value.length > 320) return null;
  let url;
  try {
    url = new URL(value);
  } catch {
    return null;
  }
  if (url.protocol !== "https:" || value !== url.origin) return null;
  // Require a DNS hostname. Split DNS can still resolve it to a LAN address.
  const dnsName = /^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z](?:[a-z0-9-]{0,61}[a-z0-9])?$/;
  return url.hostname.length <= 253 && dnsName.test(url.hostname) ? url.origin : null;
}

async function numericCode(publicKey) {
  const prefix = encoder.encode("arc-device-verification-v1\n");
  const input = new Uint8Array(prefix.length + 65);
  input.set(prefix);
  input.set(Uint8Array.from(publicKey.match(/../g), (byte) => Number.parseInt(byte, 16)), prefix.length);
  const digest = new DataView(await crypto.subtle.digest("SHA-256", input));
  return String((digest.getUint32(0) * 65536 + digest.getUint16(4)) % 100_000_000).padStart(8, "0");
}

async function start(body, db, now, pilotEnabled) {
  const numeric = body.format === "numeric";
  if (numeric && !pilotEnabled) return invalid();
  const device = typeof body.device === "string" ? body.device.trim() : "";
  if (!device || encoder.encode(device).length > 80 || /\p{C}/u.test(device) ||
      !(await validPublicKey(body.public_key))) return invalid();

  const requestID = token();
  const pollSecret = token();
  const pollHash = await hash(pollSecret);
  for (let attempt = 0; attempt < (numeric ? 1 : 4); attempt++) {
    const code = numeric ? await numericCode(body.public_key)
      : Array.from(crypto.getRandomValues(new Uint8Array(8)), (byte) => alphabet[byte & 31]).join("");
    const inserted = await db.prepare(
      `INSERT INTO pairings (code, request_id, poll_hash, device, public_key, expires_at)
       VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(code) DO NOTHING RETURNING code`,
    ).bind(code, requestID, pollHash, device, body.public_key, now + ttl).first();
    if (inserted) return reply(201, { code, request_id: requestID, poll_secret: pollSecret, expires_in: ttl, interval: 5 });
  }
  return numeric ? reply(409, { error: "code_in_use" })
    : reply(503, { error: "unavailable" }, { "Retry-After": "10" });
}

async function lookup(body, db, now) {
  const code = readCode(body.code);
  if (!code) return invalid();
  const row = await db.prepare(
    "SELECT request_id, device, public_key FROM pairings WHERE code = ? AND expires_at > ? AND offer_id IS NULL",
  ).bind(code, now).first();
  return row ? reply(200, row) : missing();
}

async function publish(body, db, now) {
  const code = readCode(body.code);
  const origin = httpsOrigin(body.origin);
  if (!code || !origin || !validToken(body.request_id) || !validToken(body.offer_id)) return invalid();

  const published = await db.prepare(
    `UPDATE pairings SET origin = ?, offer_id = ?
      WHERE code = ? AND request_id = ? AND expires_at > ? AND offer_id IS NULL
      RETURNING request_id`,
  ).bind(origin, body.offer_id, code, body.request_id, now).first();
  if (published) return reply(200, { status: "offered" });

  // An identical retry may follow a lost response. A different offer cannot replace the winner.
  const same = await db.prepare(
    "SELECT request_id FROM pairings WHERE code = ? AND request_id = ? AND expires_at > ? AND origin = ? AND offer_id = ?",
  ).bind(code, body.request_id, now, origin, body.offer_id).first();
  return same ? reply(200, { status: "offered" }) : missing();
}

async function poll(body, db, now) {
  if (!validToken(body.request_id) || !validToken(body.poll_secret)) return invalid();
  const row = await db.prepare(
    "SELECT origin, offer_id FROM pairings WHERE request_id = ? AND poll_hash = ? AND expires_at > ?",
  ).bind(body.request_id, await hash(body.poll_secret), now).first();
  if (!row) return missing();
  return row.offer_id ? reply(200, row) : reply(202, { status: "waiting" });
}
