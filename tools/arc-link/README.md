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
