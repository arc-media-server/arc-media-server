# Configure the browser linking pilot for Cloudflare staging

Add a dedicated Worker config for Git-connected deployment of the browser pilot. It uses the
staging D1 database and a workers.dev address. The staging config reuses the shared Worker,
pilot assets and migration, with separate rate-limit namespaces.

The dashboard setup guide covers applying the initial schema and connecting Cloudflare Builds.
The repository contains a database identifier and binding configuration. Cloudflare handles
deployment authentication in its dashboard integration. The Worker uses its existing logging.
