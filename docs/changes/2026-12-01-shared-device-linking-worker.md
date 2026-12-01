# Shared device linking Worker

Add a standalone Cloudflare Worker and D1 migration for short-lived TV pairing. A fresh TV
can ask for a code before it knows the media server's address. A single server offer wins
and is returned only to the waiting device's polling secret holder.

This component runs locally with Wrangler and fits the Cloudflare free-tier pilot. The
server approval UI, direct device claim and TV integration are required for end-to-end
pairing. No production resources are created by the repository change.

The Worker bounds request bodies, checks expiries, rate-limits requests and logs a fixed
message for unexpected request failures. It keeps device session credentials, passwords,
and media out of the pairing record. Tests exercise competing offers, retries, incorrect
polling secrets, expiry, cleanup and rejected inputs using the migration in a disposable
SQLite fixture.
