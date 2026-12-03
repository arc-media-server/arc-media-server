# Compress JSON answers

## What changed

Arc now gzips JSON answers of 1 KB or more when the client sends `Accept-Encoding: gzip` (`internal/api/compress.go`). It adds `Vary: Accept-Encoding` to these answers. Only `application/json` is affected. Artwork, media, downloads, subtitles and event streams pass through unchanged. HEAD requests, 204 and 304 answers, and clients that don't ask get the same bytes as before.

## Why

Lists of titles, Home rows and search results are repetitive text and usually shrink 5–10 times. That cuts download time for apps away from home or on Wi‑Fi. Browsers and most HTTP libraries already ask for compression, so the web app benefits too. Plex Media Server and Jellyfin compress their answers in the same way, and Plex for Kodi asks for it on every request. Arc for Kodi will ask for it in a companion PR.

## Decisions

- **gzip at its fastest level.** It still shrinks JSON several times over, at little processor cost on a NAS that may be converting video at the same time.
- **Answers under 1 KB stay as they are.** gzip's framing and the work would cost more than they save.
- **The request log and the Dashboard's network graph count the compressed bytes.** These are the bytes actually sent.

## Checks

- `go vet ./...`: clean.
- `go test ./...`: passed except `internal/transcode`. Those tests need an FFmpeg with the `tonemapx` filter, which this container lacks, and they don't touch this change.
- A new test covers:
  - compression and a body that unpacks unchanged;
  - no compression without `Accept-Encoding`, with `q=0`, for small answers and for non-JSON.
- No web or browser changes. Not run against real apps or a real deployment.

## Logging

Nothing new. Compression has no failure path of its own, and request logs are unchanged.
