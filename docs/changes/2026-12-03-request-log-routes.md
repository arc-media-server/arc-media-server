# The request log names routes again

## What changed

Since gzip compression (#597), every request in the log read `route="unmatched route"`. The log
finds a request's route by asking the router, and compression had been put between the two, so
it never found it. Compression now sits outside the request log; the log names the route again.

That also restores what depends on the route name:

- **"slow request" warnings** and **"request still running"** stall reports for the routes Arc
  watches (Libraries, scan status, Continue Watching, progress, watched, watchlist), and their
  entries in the request diagnostics, all silently off since #597;
- the route in the per-request debug lines (`http`), which detailed logging shows for every
  request, several a second while apps are open (artwork, progress reports and so on). That
  volume is normal; it only looked suspicious because every line said "unmatched route".

## Checks

- `go vet ./...`; `go test ./internal/api ./internal/apidoc ./cmd/...`.
- New `TestRequestLogNamesTheRoute`, through the whole server with and without
  `Accept-Encoding: gzip`. It fails on `develop` (`route="unmatched route"`) and passes here.
  `TestCompressJSON` still passes.
- Not tried: the owner's server.

## Logging

No new records: the existing request lines and slow-request warnings carry the right route again.
