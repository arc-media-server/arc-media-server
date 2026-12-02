import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { DatabaseSync } from "node:sqlite";
import { test } from "node:test";
import worker from "./worker.mjs";

const migration = readFileSync(new URL("./migrations/0001_pairings.sql", import.meta.url), "utf8");
const pair = await crypto.subtle.generateKey({ name: "ECDSA", namedCurve: "P-256" }, true, ["sign", "verify"]);
const publicKey = Buffer.from(await crypto.subtle.exportKey("raw", pair.publicKey)).toString("hex");

function fixture(t) {
  const db = new DatabaseSync(":memory:");
  t.after(() => db.close());
  db.exec(migration);
  const allow = { limit: async () => ({ success: true }) };
  const env = {
    START_LIMIT: allow,
    APPROVAL_LIMIT: allow,
    POLL_LIMIT: allow,
    PAIRINGS: {
      prepare(sql) {
        const stmt = db.prepare(sql);
        return {
          bind(...params) {
            return {
              first: async () => stmt.get(...params),
              run: async () => stmt.run(...params),
            };
          },
        };
      },
    },
  };
  const request = (route, body) => worker.fetch(new Request(`https://link.example.test/v1/pairings/${route}`, {
    method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
  }), env);
  const start = async () => {
    const res = await request("start", { public_key: publicKey, device: "Living Room TV" });
    assert.equal(res.status, 201);
    assert.equal(res.headers.get("Cache-Control"), "no-store");
    return res.json();
  };
  return { db, env, request, start };
}

test("a server can publish one offer and only the waiting TV can read it", async (t) => {
  const { db, request, start } = fixture(t);
  const { code, request_id, poll_secret } = await start();
  const credentials = { request_id, poll_secret };
  assert.equal((await request("poll", credentials)).status, 202);
  assert.equal((await request("poll", { request_id, poll_secret: "0".repeat(64) })).status, 404);
  assert.notEqual(db.prepare("SELECT poll_hash FROM pairings").get().poll_hash, poll_secret);
  const typedCode = `${code.slice(0, 4)}-${code.slice(4)}`.toLowerCase();
  const lookup = await request("lookup", { code: typedCode });
  assert.deepEqual(await lookup.json(), { request_id, public_key: publicKey, device: "Living Room TV" });

  const offer = { code: typedCode, request_id, origin: "https://arc.example.test", offer_id: "1".repeat(64) };
  assert.equal((await request("offer", { ...offer, request_id: "0".repeat(64) })).status, 404);
  const responses = await Promise.all([
    request("offer", offer),
    request("offer", { ...offer, offer_id: "2".repeat(64) }),
  ]);
  assert.deepEqual(responses.map((res) => res.status).sort(), [200, 404]);
  const approved = { ...offer, offer_id: (responses[0].ok ? "1" : "2").repeat(64) };
  assert.equal((await request("offer", approved)).status, 200);
  assert.equal((await request("lookup", { code })).status, 404);
  assert.equal((await request("poll", { request_id, poll_secret: "0".repeat(64) })).status, 404);
  assert.deepEqual(await (await request("poll", credentials)).json(), { origin: approved.origin, offer_id: approved.offer_id });
});

test("expiry applies to every route, even before cleanup", async (t) => {
  const { db, env, request, start } = fixture(t);
  const { code, request_id, poll_secret } = await start();
  const active = await start();
  const offer = { code, request_id, origin: "https://arc.example.test", offer_id: "1".repeat(64) };
  assert.equal((await request("offer", offer)).status, 200);
  db.prepare("UPDATE pairings SET expires_at = 0 WHERE code = ?").run(code);
  assert.equal((await request("lookup", { code })).status, 404);
  assert.equal((await request("offer", offer)).status, 404);
  assert.equal((await request("poll", { request_id, poll_secret })).status, 404);
  await worker.scheduled(null, env);
  assert.equal(db.prepare("SELECT code FROM pairings").get().code, active.code);
});

test("rejects malformed public keys, oversized bodies and invalid destinations", async (t) => {
  const { request, start } = fixture(t);
  assert.equal((await request("start", { device: "TV", public_key: "04" + "0".repeat(128) })).status, 400);
  assert.equal((await request("start", { device: "A".repeat(2048), public_key: publicKey })).status, 400);
  const { code, request_id } = await start();
  for (const origin of [
    "http://arc.example.test", "https://localhost", "https://127.0.0.1", "https://[::1]",
    "https://arc.example.test/path", "https://arc.example.test?x=y", "https://arc.example.test#fragment",
    "https://user@arc.example.test", "https://ARC.example.test", "https://arc.example.test:443",
  ]) {
    assert.equal((await request("offer", { code, request_id, origin, offer_id: "1".repeat(64) })).status, 400, origin);
  }
});

test("rate limits before database access and yields a retry time", async (t) => {
  const { env, request } = fixture(t);
  env.START_LIMIT = { limit: async () => ({ success: false }) };
  delete env.PAIRINGS;
  const res = await request("start", { device: "TV", public_key: publicKey });
  assert.equal(res.status, 429);
  assert.equal(res.headers.get("Retry-After"), "60");
});

test("the pilot page and its assets require an explicit staging flag", async () => {
  const calls = [];
  const env = {
    PILOT_ASSETS: {
      async fetch(request) {
        calls.push(new URL(request.url).pathname);
        return new Response("fixture asset");
      },
    },
  };
  const get = (path) => worker.fetch(new Request("https://link.example.test" + path), env);
  assert.equal((await get("/pilot/")).status, 404);
  assert.deepEqual(calls, []);
  env.PILOT_ENABLED = "true";
  const document = await get("/pilot/");
  assert.equal(document.status, 200);
  assert.equal(document.headers.get("Cache-Control"), "no-store");
  assert.equal(document.headers.get("Referrer-Policy"), "no-referrer");
  assert.match(document.headers.get("Content-Security-Policy"), /frame-ancestors 'none'/);
  assert.equal((await get("/pilot/client.js")).status, 200);
  assert.equal((await get("/index.html")).status, 404);
  assert.equal((await get("/pilot/client.js?x=1")).status, 404);
  assert.deepEqual(calls, ["/index.html", "/client.js"]);
});

test("the staging format derives an eight-digit code from the TV key and rejects a collision", async (t) => {
  const { env, request } = fixture(t);
  const key = "046b17d1f2e12c4247f8bce6e563a440f277037d812deb33a0f4a13945d898c296"
    + "4fe342e2fe1a7f9b8ee7eb4a7c0f9e162bce33576b315ececbb6406837bf51f5";
  const body = { public_key: key, device: "TV", format: "numeric" };
  assert.equal((await request("start", body)).status, 400);
  env.PILOT_ENABLED = "true";
  const started = await request("start", body);
  assert.equal(started.status, 201);
  assert.equal((await started.json()).code, "47296462");
  assert.equal((await request("start", body)).status, 409);
  const found = await request("lookup", { code: "4729-6462" });
  assert.equal(found.status, 200);
  assert.equal((await found.json()).public_key, key);
});
