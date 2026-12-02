# Arc device linking service

This standalone Cloudflare Worker introduces a waiting TV to the Arc server that approved its
code. It stores an expiring device request and an optional server offer. Arc Server owns
authentication, signs users in, and issues and revokes device sessions. Playback goes directly
between the TV and Arc Server.

The Worker is the first component. Arc Server approval, the device proof and session claim,
and TV screens are separate integration work. The public deployment gate includes verification
that the approver can check the device's key against what the TV shows, plus an independent
security review and testing on a remote TV.

## Local development

From this directory, use Node 24 and Wrangler 4.36 or later. The zero database ID in
`wrangler.jsonc` is for local development.

```sh
node --test worker.test.mjs
npx wrangler@4.50.0 d1 migrations apply arc-link --local
npx wrangler@4.50.0 dev --local
```

For a future preview deployment, create an isolated D1 database in the target Cloudflare
account and use its ID in a deployment-specific copy of the Wrangler config. Apply the
migration to that database, then deploy with a preview hostname. The production hostname
and production database are assigned during rollout. Rate-limit namespace IDs should be
unique in the account. Keep request-body capture off on the linking routes.

## Pairing endpoints

Routes take JSON in a POST body of at most 2 KiB. Requests use HTTPS outside local development.
Responses use `Cache-Control: no-store`.

| Route | Body | Result |
| --- | --- | --- |
| `/v1/pairings/start` | `device`, `public_key` | 201 with `code`, `request_id`, `poll_secret`, `expires_in`, `interval` |
| `/v1/pairings/lookup` | `code` | 200 with `request_id`, `device`, `public_key` while awaiting an offer |
| `/v1/pairings/offer` | `code`, `request_id`, `origin`, `offer_id` | 200 once one offer wins or the publisher repeats the same offer |
| `/v1/pairings/poll` | `request_id`, `poll_secret` | 202 while waiting, 200 with `origin` and `offer_id` when offered |

The TV generates an ephemeral P-256 key. `public_key` is a lowercase hex encoding of the
65-byte uncompressed SEC1 public point. A device label is at most 80 UTF-8 bytes and must be
treated as untrusted text by the approving client. IDs and polling secrets are 32 random bytes
encoded as lowercase hex. Arc Server generates the offer ID. The worker stores a hash of the
polling secret. The TV polls at the returned interval in seconds and stops at expiry or when
leaving its setup screen. Use the exact normalized HTTPS server origin, with a DNS hostname
and an optional nondefault port.

A 404 for a pairing means the request is unavailable in that operation. It covers incorrect
credentials, expiry, or an already published lookup. A 429 includes `Retry-After`. A 503 means
an operational failure and can be retried within the original deadline.

## Security and operations

Anyone who knows a manual code can look up its public key and present a server offer. A device
label is descriptive only. Keep the code private during its five-minute lifetime. An offer
does not grant a session. Arc Server must bind its approval to the TV key, verify a fresh
proof from that key, enforce the approved profile scope, and recheck permissions before
issuing its own session. TV clients must anchor their claim to the offered HTTPS origin
and send only the current pairing proof at that stage. The Worker never fetches the origin.

Cloudflare rate limits are approximate and per location. They protect routine budgets but
offer no guarantee against distributed quota exhaustion. Monitor requests and D1 rows written
during the free-tier pilot. Polling is read-only, and expired records are rejected immediately
and removed in bounded batches by cron. Unexpected request failures return a generic 503 and
emit a fixed diagnostic message. The Worker keeps session credentials and media off Cloudflare.

## Browser-only staging pilot

The optional **TV linking pilot** page plays the role of a fresh TV. A second browser approves
the code in Arc's usual **Link a Device** page. The pilot shows the offered HTTPS origin before
connecting to it. After the direct claim it shows which profile and libraries Arc granted. It can
test profile selection, PIN unlock and device sign-out. It keeps the key and device session in
memory for the lifetime of the page.

For a remote pilot, use an isolated staging Worker, an isolated D1 database, and an Arc staging
instance with the shared web approval API. Give Arc a public HTTPS hostname under **Settings →
Access & devices → Remote access**, and set the server's `AMS_LINK_SERVICE_URL` to the staging
Worker origin. Also set `AMS_LINK_NUMERIC_PILOT=true` on the Arc server to accept manual
eight-digit codes. Serve the pilot on the Worker origin so it can reach `/v1/pairings/*` directly.
The Arc calls use its versioned bearer API and omit cookies across origins. Arc needs a trusted
TLS certificate on the advertised hostname for a regular browser.

The Worker ships with `PILOT_ENABLED=false`. In a copy of the Worker config for staging, set a
distinct Worker name, the test D1 database ID, the preview hostname, and
`PILOT_ENABLED="true"`. Apply the D1 migration and deploy that config. The test page is at
`/pilot/`. For local development, apply the local migration first and run:

```sh
npx wrangler@4.50.0 dev --local --var PILOT_ENABLED:true
```

### Deploy staging from the Cloudflare dashboard

Use the dedicated `arc-link-staging` Worker config in `tools/arc-link/staging`. It reuses the
Worker and pilot files, binds the staging D1 database, and enables the pilot on the Worker's
`workers.dev` address. The account needs an active `workers.dev` subdomain.

1. Open the `arc-link-staging` D1 database in the dashboard. In **Console**, run the two statements
   from [the initial migration](migrations/0001_pairings.sql) once. Workers Builds' default token
   can deploy the Worker, while D1 schema writes can be done through the database console.
2. In **Workers & Pages**, connect the `arc-link-staging` Worker to the GitHub repository.
   Set **Path** to `tools/arc-link/staging` and leave the build command empty.
   In the Worker's **Settings → Build → Branch control**, set **Production branch** to
   `codex/shared-link-pilot`. If the creation wizard starts the first build from the default branch, change
   this setting before starting another build. Use this deploy command:

   ```sh
   npx --yes wrangler@4.50.0 deploy
   ```

3. Disable preview builds for this staging Worker. If the dashboard requires a preview
   command, enter `npx --yes wrangler@4.50.0 versions upload`.
4. Check that the new build shows the `codex/shared-link-pilot` branch. A merge into that branch can trigger a
   build. For a manual build, create a Deploy Hook for `codex/shared-link-pilot` under **Settings → Build →
   Deploy Hooks** and send an HTTP POST to the hook URL. Keep that URL private.
5. When the deployment succeeds, open `/pilot/` on its `workers.dev` address. Use the address
   without that path as the Arc staging server's `AMS_LINK_SERVICE_URL`.

Use the preview hostname or localhost to open the page itself. Use a staging Arc HTTPS
hostname for the direct claim, including when the Worker is running locally.

1. Open the pilot from the test device's browser. For the remote check, use mobile data or a
   different network from the Arc server. Select **Start linking**.
2. For household access, enter the eight-digit code while signed in as Arc's owner, check the
   device name and select **Link**. Confirm the server address on the test page, choose a household
   profile and enter its PIN if prompted. Check that only its library access is shown.
3. For a friend, create a fresh invite in staging. Accept it in another browser and choose
   **Link a TV**. Enter the new code and approve as the friend. The test page should show
   that friend directly, with that friend's library access.
4. Select **Sign out test device** after each run. If a tab closes before sign-out, the staging
   owner can revoke that device in **Settings → Access & devices → Devices**.

The page exercises browser-to-Worker and browser-to-Arc pairing. Native app startup and media
playback are separate acceptance checks.
