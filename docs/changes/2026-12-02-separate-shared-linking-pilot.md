# Move the shared TV linking pilot out of the regular development image

The hosted linking Worker, shared approval screens and browser pilot are maintained on
`codex/shared-link-pilot`. Its test image is
`ghcr.io/arc-media-server/arc-media-server:linking-pilot`.

Regular development builds continue to support direct linking against a known Arc server.
Migration 0080 and the profile-bound session checks are retained so existing databases
remain compatible and a previously issued device session keeps its original scope.

[Shared TV linking rollout](https://github.com/arc-media-server/arc-media-server/issues/581)
tracks the work before the pilot returns to the standard builds. The pilot retains its
existing diagnostics.
