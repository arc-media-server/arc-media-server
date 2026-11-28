# Offline downloads — backend handoff for native clients

Arc prepares original and converted movie or episode downloads with offline bundles and
authenticated resumable transfer for #62. Use `/api/v1` and the generated OpenAPI reference.
Offline progress synchronization and native acceptance are tracked separately.

## Discover and select

`GET /capabilities` adds `downloads_original` with supported/available/allowed axes. Available means
the bundle manager is configured, not that disk space/source media is guaranteed. Preparation
remains separately advertised. For quality presets, check `downloads_converted` and use the
returned `download_qualities` list. Only offer a preset when the capability is supported,
available and allowed. A missing capability means unsupported. Admins are allowed; other profiles need the admin-managed `allow_downloads` grant.

Use the existing accessible item/file API to select an explicit original file ID. POST/downloads
still accepts item_id/file_id/mode=original/idempotency_key, with no path or caller-supplied owner.
Multipart and shared-episode files return HTTP 422. An original retains all embedded tracks;
its stored HDR/audio facts do not prove the device can decode/output them. Original preparation does not convert the file.

For a converted copy, send `mode: "converted"` and the preset's `id` as `quality`, for example:

```json
{"item_id":"returned-movie-or-episode-id","file_id":42,"mode":"converted","quality":"720p","idempotency_key":"client-operation-1"}
```

| ID | Maximum picture size | Video bitrate cap |
|---|---|---|
| `1080p` | 1920 × 1080 | 8 Mbps |
| `720p` | 1280 × 720 | 4 Mbps |
| `480p` | 852 × 480 | 1.5 Mbps |

The preset caps size and video bitrate while keeping aspect ratio and avoiding upscaling.
The result is an SDR H.264 MP4 with the default audio track (or the first when none is marked
default), converted to AAC stereo. Supported external captions still transfer as separate assets.
Embedded subtitles appear as omitted assets in the manifest. Choose Original to retain embedded
tracks. HDR inputs require a detected tone mapper. Dolby Vision profile 5 requires Original.
Encoded size depends on content and is reported once the download is ready.


Records are bound to profile AND authenticated device session. A new token is a new scope; there
is no cross-token adoption. Normal session/Bearer authentication is required for every route,
including asset URLs. Store credentials in the platform credential store, never in URLs or logs. Retain registered download IDs until explicitly released, including
failed/unavailable operations; this slice has no bulk release or abandoned-record expiry API.

## Prepare and read a manifest

POST/downloads is durable and idempotent within that scope:201 new,200 replay,409 changed selection
under the same key, including changes to the chosen quality. A preset with Original or an unknown
preset returns 422. Submitting a converted request when the encoder is unavailable returns 503.
Poll the descriptor with backoff. State is preparing/ready/failed. Ready adds the media digest.
For a pending or failed conversion, `size` is zero. The server pauses original hashing and defers
starting new encodes during foreground playback. With hardware acceleration enabled, converted
downloads use the same tested H.264 device as playback. Decoding, resizing, and tone mapping still
use the software pipeline. Live hardware playback can interrupt a download encode, which starts
again after the encoder is free. If hardware is off, unavailable, or the encoder rejects the
file, Arc uses bounded software encoding threads. A failed record needs release and a new
operation. GET/HEAD never starts a hash, probe, scan or provider call.

Converted descriptors may include `progress_percent` on create/replay, list and detail.
Use a determinate bar when present. While preparing, the integer percentage estimates
encoded media time (0–99). Arc holds it at 99 while it verifies and publishes the file.
Ready converted copies report 100. The field is absent for queued work, original downloads,
failed attempts and older servers. Progress can restart from the beginning after a server
restart, if live playback takes the encoder, or after a CPU retry. Downloading the ready file
has its own progress based on received bytes.


`GET /downloads/{id}/manifest` returns200 only for current ready preparation with its stored bundle.
Its fields are:

| Field | Meaning |
|---|---|
| download_id, revision | Opaque attempt identity. Persist with partial/local files. Never mix attempts. |
| server_id, profile_id | Bind local records to the correct server/profile. A database restore is not proof of fresh media. |
| mode, quality | `original` or `converted`. Only converted copies include a quality ID. |
| item | Explicit prepared snapshot: ID/kind/title, optional overview/year/series ID/title/season/episode, duration_ms/container/streams. Unknown facts remain unknown. Episode numbers use the server display order at preparation time. |
| assets | Selected media representation plus supported available artwork/caption snapshots: id/role/url/media_type/size/sha256 and optional language/forced/hearing_impaired. URLs are server-relative and authenticated. |
| unavailable | Known omitted optional assets, with role/reason_code and optional language. Do not infer that every possible sidecar format has been discovered or supported. |

The title/technical/numbering snapshot is fixed for that preparation, independent of later metadata
edits. No host paths, provider URLs, session hashes, idempotency keys or private source keys.
Manifest assets are immutable attempt-owned copies except the original media, which remains on the
source disk. Source freshness and final client integrity verification remain necessary.

Supported small assets: uploaded/local/already-cached poster/backdrop/logo and up to eight discovered
external SRT/WebVTT text captions. Preparation never fetches artwork/providers or extracts captions
with FFmpeg. Original embedded tracks remain unchanged. ASS/SSA, image/unknown external formats,
unavailable cached artwork and oversized/non-UTF8 text assets are explicitly unsupported/unavailable.
Clients choose among the assets actually returned.

Internal bounds:5MiB per artwork,2MiB per caption,24MiB per prepared small-asset bundle,
256KiB serialized metadata and256MiB logical derived-asset storage budget. One temporary bundle
can be staged before the global publication check. These are internal safety bounds, not an
ordinary settings screen or a device free-space guarantee. Release unused records to reclaim
Arc-owned snapshots; no original source is removed. Budget/storage failure leaves preparation
failed/bundle_unavailable; it does not publish a partial ready manifest.

Converted copies share the same authenticated manifest, revision, transfer and cleanup lifecycle.
The technical manifest fields describe the encoded file. The server limits staged and ready
converted media to 32 GiB total and each encode to 8 GiB, with a 512 MiB free-space reserve at
admission on platforms that report available space. Clients can release each server record after
verifying and publishing the whole local bundle. A conversion that reaches the storage limit fails
with `conversion_storage_limit` and publishes no ready media. Other conversion failure codes
distinguish unavailable encoding, unsupported video, unavailable tone mapping, an unreadable
source, encoder failure and unavailable or incomplete output.


## Transfer and resume

GET each asset URL with the same token. Full200, single-range206; open-ended/suffix ranges work.
HEAD returns equivalent full headers without a body and ignores Range. Content-Length/type,
Accept-Ranges:bytes, safe generated attachment name and private/no-store are supplied.
Malformed, unsatisfiable or multiple ranges return JSON416 with Content-Range:bytes */size.

No ETag or Last-Modified resume validator is promised. Any If-Range returns full200: replace the
partial file, never append that response. Plain Range can resume the exact same manifest asset.
The server does not silently replace an asset with a newer revision. If a source changes, obtain
fresh preparation rather than concatenate different representations. HEAD does not validate a
client's complete digest or establish device-local completion.

Always verify full assembled byte count AND SHA256, then atomically publish the local file.
A digest mismatch discards/reprepares; it can occur when external software edits source bytes
without changing all detectable metadata. Repeated ranges and successful responses are not a
truthful global completion percentage. Track queued/downloading/paused/verifying/available locally.

One live transfer per profile/session, four server-wide. Saturation gives 429 and Retry-After: 3.
The transfer itself does not start an encoder, create playback or change progress/history. Disk/network
contention can still affect playback; no throughput or production playback-performance claim.

## Errors, revocation and recovery

401 normal invalid/unselected session;403 withdrawn/missing grant;404 unknown/foreign/hidden record
or asset.409 unready/changed source, absent snapshot or missing/changed stored asset: release and
prepare a new operation if needed.503/Retry-After:3 for maintenance admission. Ordinary database
failure follows retryable server errors, not an invented credential failure.

After headers, source/access failure aborts the stream; there is no appended error JSON. Handle
truncated bodies/reset streams and recheck descriptor/permissions before resuming. Server checks
target250ms between available operations and can interrupt blocked socket writes. Blocked OS
read/stat operations and downstream/proxy-buffered bytes cannot be recalled. Already copied media
cannot be remotely erased; this is not DRM.

DELETE/downloads/{id} releases server bookkeeping and derived copies after active reader leases
finish, and interrupts active work. It never deletes source or client-local media. Release remains
allowed to an authenticated owner whose grant was withdrawn. Session/profile/library deletion,
FK cascades, restart and restore trigger root-owned orphan reconciliation. Cleanup runs periodically,
not inside each request. A database-only backup does not contain derived files; missing copies give
409 and need reprepare. Pending work restarts safely; no partial snapshot is promoted to ready.

Preparation, transfer and cleanup retain catalog ownership. Online restore/destructive maintenance
returns busy until active work finishes/cancels; long transfers can postpone restore. Store closure
waits for actual owned work. Migrations0069/0070 invalidate earlier unbound/no-snapshot records,
retaining their IDs but clearing digests and requiring release/new preparation. Reconcile migration
numbers with the final merged main before shipping the stack.

## Client integration

1. Gate controls on the implemented capability/grant and ordinary per-item/file availability.
2. Register an operation; persist server/profile/revision and poll with backoff.
3. Save manifest and partial paths before starting authenticated background transfers. Check free space.
4. Resume only the same asset; replace on200, reconcile on416, reprepare on confirmed stale409.
5. Verify complete size/digests and publish locally; retain metadata/artwork/captions for offline browsing.
6. Test actual device suspension/kill/relaunch, airplane-mode playback/captions, storage exhaustion,
   profile switching/sign-out and reconnection. Hide profile-scoped local media on sign-out and offer
   local deletion. Do not promise remote deletion, decoder/HDR output or OS background execution.
7. Keep offline watch-state local until a separately implemented versioned sync API exists. Do not
   send delayed offline events through live playback/progress routes or invent online watch history.

API field additions are additive. The generated reference and tests take precedence over the old
broader proposal. Server fixtures do not establish iOS/Android/tvOS acceptance or close #62.
