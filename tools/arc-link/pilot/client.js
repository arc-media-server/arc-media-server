const byID = (id) => document.getElementById(id);
const encoder = new TextEncoder();
const pairingAPI = "/v1/pairings/";
const arcAPI = "/api/v1";
const stages = ["start", "codes", "destination", "result"];
const hexID = /^[a-f0-9]{64}$/;
let pairing;

function show(stage, message) {
  for (const id of stages) byID(id).hidden = id !== stage;
  byID("status").textContent = message;
}

function reset(message = "Ready to create a link code.") {
  pairing?.controller.abort();
  pairing = undefined;
  for (const id of ["code", "origin", "profile-heading", "profiles", "library-list"]) {
    byID(id).textContent = "";
  }
  byID("pin").value = "";
  byID("profile-form").hidden = true;
  byID("libraries").hidden = true;
  show("start", message);
  byID("start").querySelector("button").disabled = false;
}

function getHex(value) {
  return Array.from(new Uint8Array(value), (v) => v.toString(16).padStart(2, "0")).join("");
}

function verificationInput(publicKey) {
  const prefix = encoder.encode("arc-device-verification-v1\n");
  const value = new Uint8Array(prefix.length + publicKey.byteLength);
  value.set(prefix);
  value.set(new Uint8Array(publicKey), prefix.length);
  return value;
}

// Web Crypto returns the two fixed-width ECDSA integers. The Arc API expects DER.
function toDER(rawSignature) {
  const raw = new Uint8Array(rawSignature);
  if (raw.length !== 64) throw new Error("This browser returned an unsupported signature.");
  const integer = (half) => {
    let i = 0;
    while (i < half.length - 1 && half[i] === 0) i++;
    const bytes = Array.from(half.subarray(i));
    if (bytes[0] >= 128) bytes.unshift(0);
    return [2, bytes.length, ...bytes];
  };
  const values = [...integer(raw.subarray(0, 32)), ...integer(raw.subarray(32))];
  return new Uint8Array([0x30, values.length, ...values]).buffer;
}

async function request(current, url, { body, token } = {}) {
  const headers = {};
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (token) headers.Authorization = "Bearer " + token;
  const res = await fetch(url, {
    method: body === undefined ? "GET" : "POST",
    body: body === undefined ? undefined : JSON.stringify(body),
    headers,
    credentials: "omit",
    redirect: "error",
    referrerPolicy: "no-referrer",
    cache: "no-store",
    signal: AbortSignal.any([current.controller.signal, AbortSignal.timeout(10000)]),
  });
  return {
    status: res.status, ok: res.ok, retry: Number(res.headers.get("Retry-After")),
    data: res.ok && res.status !== 204 ? await res.json() : undefined,
  };
}

function validOrigin(value) {
  try {
    const url = new URL(value);
    return url.protocol === "https:" && url.origin === value && url.hostname.includes(".");
  } catch {
    return false;
  }
}

function wait(ms, signal) {
  return new Promise((resolve, reject) => {
    if (signal.aborted) return reject(signal.reason);
    const timer = setTimeout(() => {
      signal.removeEventListener("abort", abort);
      resolve();
    }, ms);
    function abort() {
      clearTimeout(timer);
      reject(signal.reason);
    }
    signal.addEventListener("abort", abort, { once: true });
  });
}

async function waitForOffer(current, intervalMS, expiresAt) {
  let delay = intervalMS;
  while (Date.now() < expiresAt) {
    await wait(Math.min(delay, expiresAt - Date.now()), current.controller.signal);
    if (Date.now() >= expiresAt) break;
    const poll = await request(current, pairingAPI + "poll", {
      body: { request_id: current.requestID, poll_secret: current.pollSecret },
    });
    if (poll.status === 202) {
      delay = intervalMS;
      continue;
    }
    if (poll.status === 429 || poll.status === 503) {
      delay = Math.max(2 * intervalMS, poll.retry * 1000);
      continue;
    }
    if (poll.status === 404) break;
    if (!poll.ok || !validOrigin(poll.data?.origin) || !hexID.test(poll.data?.offer_id)) {
      throw new Error("The linking service returned an invalid offer. Get a new code.");
    }
    current.origin = poll.data.origin;
    current.offerID = poll.data.offer_id;
    current.pollSecret = undefined;
    byID("origin").textContent = current.origin;
    show("destination", "Approved. Confirm the server to finish linking.");
    return;
  }
  reset("The pairing code expired. Start again for a new code.");
}

byID("start").addEventListener("submit", async (event) => {
  event.preventDefault();
  if (pairing) return;
  if (!globalThis.crypto?.subtle) {
    return reset("Open this pilot page over HTTPS or on localhost.");
  }
  const current = { controller: new AbortController() };
  pairing = current;
  event.submitter.disabled = true;
  show("start", "Creating a pairing code…");
  try {
    let start;
    let expectedCode;
    for (let attempt = 0; attempt < 3; attempt++) {
      const keys = await crypto.subtle.generateKey({ name: "ECDSA", namedCurve: "P-256" }, false, ["sign", "verify"]);
      current.privateKey = keys.privateKey;
      const publicKey = await crypto.subtle.exportKey("raw", keys.publicKey);
      const fingerprint = getHex(await crypto.subtle.digest("SHA-256", verificationInput(publicKey))).slice(0, 12);
      expectedCode = String(Number.parseInt(fingerprint, 16) % 100_000_000).padStart(8, "0");
      start = await request(current, pairingAPI + "start", {
        body: { device: byID("device").value.trim(), public_key: getHex(publicKey), format: "numeric" },
      });
      if (start.status !== 409) break;
    }
    if (!start.ok) throw new Error("Could not start linking. Check the device name or try again shortly.");
    const { code, request_id, poll_secret, interval, expires_in } = start.data ?? {};
    if (code !== expectedCode || !hexID.test(request_id) || !hexID.test(poll_secret) ||
        !Number.isInteger(interval) || interval < 1 || !Number.isInteger(expires_in) || expires_in < 1 || expires_in > 300) {
      throw new Error("The linking service returned an invalid code.");
    }
    current.requestID = request_id;
    current.pollSecret = poll_secret;
    byID("code").textContent = code.slice(0, 4) + "–" + code.slice(4);
    show("codes", "Waiting for approval.");
    await waitForOffer(current, interval * 1000, Date.now() + expires_in * 1000);
  } catch (error) {
    if (pairing === current) reset(error instanceof TypeError ? "Could not reach the linking service." : error.message);
  }
});

for (const id of ["cancel", "change"]) {
  byID(id).addEventListener("click", () => reset("Pairing cancelled."));
}

byID("connect").addEventListener("click", async (event) => {
  const current = pairing;
  if (!current?.privateKey) return;
  const button = event.currentTarget;
  button.disabled = true;
  byID("change").disabled = true;
  show("destination", "Connecting directly to Arc…");
  try {
    const base = current.origin + arcAPI + "/auth/link/shared/";
    const challenge = await request(current, base + "challenge", { body: { offer_id: current.offerID } });
    if (!challenge.ok || !hexID.test(challenge.data?.challenge)) throw new Error("Could not get a challenge. Start with a new TV code.");
    const message = ["arc-device-claim-v1", current.origin, current.requestID, current.offerID, challenge.data.challenge].join("\n");
    const raw = await crypto.subtle.sign({ name: "ECDSA", hash: "SHA-256" }, current.privateKey, encoder.encode(message));
    const claim = await request(current, base + "claim", {
      body: { offer_id: current.offerID, signature: getHex(toDER(raw)) },
    });
    if (!claim.ok || typeof claim.data?.token !== "string" || !claim.data.token) throw new Error("Arc could not issue a session. Start with a new TV code.");
    current.token = claim.data.token;
    current.privateKey = undefined;
    byID("profile-heading").textContent = "TV linked";
    show("result", "Checking profile access…");
    await loadProfile(current);
  } catch (error) {
    if (pairing !== current) return;
    if (current.token) {
      show("result", "The TV linked, but profile access could not be loaded. Sign out and try again.");
    } else {
      reset(error instanceof TypeError ? "Could not reach the Arc server over HTTPS." : error.message);
    }
  } finally {
    button.disabled = false;
    byID("change").disabled = false;
  }
});

function updatePIN() {
  const selected = pairing?.profiles?.find((profile) => profile.id === byID("profiles").value);
  byID("pin-field").hidden = !selected?.has_pin;
  byID("pin").required = !!selected?.has_pin;
  byID("pin").value = "";
}

async function loadProfile(current) {
  const base = current.origin + arcAPI;
  const response = await request(current, base + "/auth/status", { token: current.token });
  if (!response.ok || !response.data?.signed_in) throw new Error("The test session is unavailable.");
  const { profile, profiles, friend } = response.data;
  current.profiles = profiles;
  const profileForm = byID("profile-form");
  const libraries = byID("libraries");
  profileForm.hidden = !!profile;
  libraries.hidden = !profile;
  if (profile) {
    byID("profile-heading").textContent = (friend ? "Friend profile: " : "Household profile: ") + profile.name;
    const result = await request(current, base + "/libraries", { token: current.token });
    if (!result.ok || !Array.isArray(result.data)) throw new Error("The library list could not be loaded.");
    const names = result.data.length ? result.data.map((library) => library.name) : ["No libraries available to this profile."];
    byID("library-list").replaceChildren(...names.map((name) => {
      const entry = document.createElement("li");
      entry.textContent = name;
      return entry;
    }));
    show("result", "Profile access verified.");
    return;
  }
  byID("profile-heading").textContent = profiles.length === 1 && !response.data.password_session
    ? "Unlock the assigned profile"
    : "Choose a household profile";
  byID("profiles").replaceChildren(...profiles.map((choice) => new Option(choice.name, choice.id)));
  updatePIN();
  show("result", "The server has linked this TV. Select an available profile to continue.");
}

byID("profiles").addEventListener("change", updatePIN);
byID("profile-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const current = pairing;
  if (!current?.token) return;
  const button = event.submitter;
  button.disabled = true;
  try {
    const unlocked = await request(current, current.origin + arcAPI + "/auth/profile", {
      token: current.token, body: { id: byID("profiles").value, pin: byID("pin").value },
    });
    byID("pin").value = "";
    if (!unlocked.ok) throw new Error("Could not unlock this profile. Check its PIN or try again.");
    await loadProfile(current);
  } catch (error) {
    if (pairing === current) show("result", error.message);
  } finally {
    button.disabled = false;
  }
});

byID("sign-out").addEventListener("click", async (event) => {
  const current = pairing;
  if (!current?.token) return;
  const button = event.currentTarget;
  button.disabled = true;
  try {
    const res = await request(current, current.origin + arcAPI + "/auth/logout", { token: current.token, body: {} });
    if (!res.ok) throw new Error("Sign-out failed.");
    reset("The test device signed out.");
  } catch {
    if (pairing === current) show("result", "Could not sign out. Try again or revoke the device from Arc.");
  } finally {
    button.disabled = false;
  }
});

window.addEventListener("pagehide", () => pairing?.controller.abort());
window.addEventListener("pageshow", (event) => { if (event.persisted) reset(); });
