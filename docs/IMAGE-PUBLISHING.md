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
| A merge into `main` that changes `release/version.txt` | Git tag `vX.Y.Z`, GitHub Release with the supplied notes and both installers, and Docker tags `:vX.Y.Z`, `:<full commit SHA>`, and `:latest` |
| Manual **Release Arc Server** run on `main` | Retry publishing the current release version |

`main` is the release branch. Merging the release PR authorises automatic publication. The release
workflow waits for the full Linux, PostgreSQL, browser and container checks, the multi-architecture
Docker image, and the Windows and macOS installer smoke checks. All three packages use the same
commit and version. ARM Docker and Intel Mac binaries are built as part of the respective jobs.

The publication job stages the installers in a draft GitHub Release, tags the versioned Docker
image, publishes the GitHub Release, then updates Docker's `:latest` tag. GitHub Releases and
GHCR are separate services. If publishing fails partway through, keep the release commit at the
tip of `main` and rerun the failed workflow to finish publication. The retry can finish a draft
or restore `:latest` from the version tag of an already published release. Changing the version
requires a new release PR. Pull requests open without automatic Actions jobs.

## Moving from development `:latest`

Switch deployments intended for development testing to `:develop` once the first develop build
exists. The first published release moves `:latest` to the release channel. Existing image tags
keep their contents until replaced by a build for that channel. To test the current development
commit without moving the development channel, use the manual Docker workflow and its
`:develop-<full commit SHA>` tag.

## After the move to the organisation (28 October 2026)

The repository moved from the owner's account to the `arc-media-server` organisation. New images
are published as `ghcr.io/arc-media-server/arc-media-server` (the name comes from the repository).
Images published before the move stay at `ghcr.io/jonzauk/arc-media-server`; nothing deletes or
moves them.

The upgrade/rollback check in full verification starts from a pinned older image,
`ghcr.io/jonzauk/arc-media-server:2a7029a…`, so it tests a real upgrade across many changes. That
package belongs to the owner's personal account, and the organisation's workflow can only read it
once the package grants access: on GitHub, open the owner's profile → Packages →
arc-media-server → Package settings → Manage Actions access → Add repository →
`arc-media-server/arc-media-server`, role Read. Without that, full verification fails at
"docker pull" and publishes nothing (the gate fails closed). Re-pointing the check at the first
organisation image would avoid the step but would test a much smaller upgrade, so it was not done.
