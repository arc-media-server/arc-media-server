# Arc development images and releases

Open feature PRs against `develop`. Promote a tested set of changes with a PR from `develop`
to `main`. Set a fresh version in [release/version.txt](../release/) and write the GitHub release
notes in `release/notes.md` as part of that PR. Merge promotion PRs with a merge commit so
GitHub keeps the shared branch history. After a release, merge changes made only on `main`
back into `develop` before the next promotion.

| Trigger | Output |
| --- | --- |
| Code push to `develop` | Docker image for amd64 and arm64 tagged `:develop` and `:develop-<full commit SHA>` |
| Manual **Docker image** run | Docker image tagged `:develop-<full commit SHA>`, with full verification selected by default |
| Manual **Native installers** run | Windows and macOS test artifacts for the chosen commit |
| A merge into `main` that changes `release/version.txt` | Git tag `vX.Y.Z`, GitHub Release with the supplied notes and both installers, and Docker tags `:vX.Y.Z`, `:<full commit SHA>`, `:release`, and `:latest` |
| Manual **Release Arc Server** run on `main` | Retry publishing the current release version |

`main` is the release branch. Merging the release PR authorises automatic publication. The release
workflow waits for the full Linux, PostgreSQL, browser and container checks, the multi-architecture
Docker image, and the Windows and macOS installer smoke checks. The Linux server, race and
browser suites run in parallel. All three packages use the same commit and version. ARM Docker and Intel Mac binaries are built as part of the respective jobs.

The publication job stages the installers in a draft GitHub Release, tags the versioned Docker
image, publishes the GitHub Release, then points Docker's `:release` and `:latest` tags to the
same versioned image. GitHub Releases and
GHCR are separate services. If publishing fails partway through, keep the release commit at the
tip of `main` and rerun the failed workflow to finish publication. The retry can finish a draft
or restore both channel tags from an already published version tag. Changing the version
requires a new release PR. Pull requests open without automatic Actions jobs.

## Shared TV linking pilot

The `codex/shared-link-pilot` branch publishes a multi-architecture image at
`ghcr.io/arc-media-server/arc-media-server:linking-pilot` and an immutable
`:linking-pilot-<full commit SHA>` tag. Code pushes and manual **Docker image** runs on this
branch publish only these pilot tags. The settings for the existing pilot still apply.
Use separate test data for the pilot so its configuration and future migrations stay
independent of the normal development instance.

Configure Cloudflare staging builds to use the same branch. See
[the staging Worker instructions](../tools/arc-link/README.md).

## Moving from development `:latest`

Switch deployments intended for development testing to `:develop` once the first develop build
exists. After the first published release, use `:release` to follow verified releases or
`:latest` as its alias. Use `:vX.Y.Z` to pin a specific release. To test the current development
commit without moving the development channel, use the manual Docker workflow and its
`:develop-<full commit SHA>` tag.

## After the move to the organisation (28 October 2026)

The repository moved from the owner's account to the `arc-media-server` organisation. New images
are published as `ghcr.io/arc-media-server/arc-media-server` (the name comes from the repository).
Images published before the move stay at `ghcr.io/jonzauk/arc-media-server`; nothing deletes or
moves them.

The upgrade and rollback check rebuilds the pinned `2a7029a` source commit on the runner. That
preserves the established migration baseline and lets the checks run without access to the
historical image in the personal registry.
