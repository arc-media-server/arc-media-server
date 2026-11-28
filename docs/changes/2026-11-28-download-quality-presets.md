# Server download quality presets

Arc's download API now accepts a preset per movie or episode download. The original-file
option keeps its existing transfer behavior. The server advertises converted downloads
and their supported presets through `GET /api/v1/capabilities`. The API contract and
request examples are in the [offline download guide](../DOWNLOADS-OFFLINE-API.md).

## Decisions

Plex offers original and lower-quality downloads through an app-wide preference. Arc's
server takes the quality per request so a client can use its own default and still let
someone choose a smaller copy for a particular title. The presets are 1080p, 720p and
480p. They limit resolution and bitrate without enlarging the source. [Plex Downloads FAQ](https://support.plex.tv/articles/downloads-sync-faq/)

Converted copies use H.264 and one stereo AAC track in an MP4. They preserve supported
external text captions as separate assets. Select Original to keep all embedded audio and
subtitle tracks and source HDR. HDR conversion needs tone mapping and Dolby Vision profile
5 uses Original. The single download worker waits for an idle playback window before
starting an encode. Encodes already in progress use bounded software threads. Converted
files live under Arc's download bundle storage and share its existing release and cleanup
lifecycle. The server applies separate per-file and total converted-media limits.

Migration 0076 records the preset and final encoded byte count. Existing original records
retain their source sizes and identities. Download revisions, grants, visibility checks,
ownership, ranges and digests apply to both modes.

## Logging

The worker logs one start and outcome per attempt with the download ID, requested mode and
quality, elapsed time, and either byte count or a stable failure code. Shutdown and discarded
attempts stay at debug. Paths, media names, tokens and encoder output are excluded.

## Validation

Server fixtures cover real FFmpeg output for every preset, the default audio track, same-key
retries, quality conflicts, actual size and digest, and byte ranges. They check that a missing
derivative returns 409 and that releasing a running conversion cancels preparation and clears
its staging files. Native app controls, device playback and production throughput need
separate validation.
