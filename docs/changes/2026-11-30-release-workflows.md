# Separate Arc Server development and releases

- Feature merges into `develop` publish Docker images tagged `:develop` and
  `:develop-<commit SHA>`. Manual Docker builds publish the development commit tag.
- A version change merged into `main` runs the existing full Docker verification alongside
  the Windows and macOS installer builds. All three packages use the same commit and version.
- The release PR supplies the version and Markdown notes. Publication stages the native assets,
  publishes the versioned Docker image and GitHub Release, then moves Docker's `:latest`.
- Separate manual installer builds remain available. The native packages use the existing signing
  configuration. See [publishing and the channel transition](../IMAGE-PUBLISHING.md).
- Workflow job logs show build, validation and publishing failures. Server logging is unchanged.

## Verification

- Production web build, TypeScript, Go vet, all Go tests with the release FFmpeg build, two
  Playwright setup journeys, and a versioned server startup passed locally.
- The publication script passed simulated checks for missing assets, invalid versions, stale
  commits, tag collisions, publish order and recovery from a failed `:latest` update.
- Hosted Windows and macOS smoke tests passed with version `0.1.0`. [Installer validation](https://github.com/arc-media-server/arc-media-server/actions/runs/46412529633)
- Hosted Docker installation, persistence, upgrade and full-directory rollback passed with
  the locally built historical image. [Container validation](https://github.com/arc-media-server/arc-media-server/actions/runs/46413368061)
- Public GitHub Release creation and GHCR promotion were simulated. Native desktop checks ran on
  hosted runners.
- Disposable PostgreSQL runtime, upgrade, recovery and parity checks passed after the download
  test began waiting for server-side cleanup. The two slower startup and artwork fixtures passed
  under the race detector after their waits were adjusted.
- The earlier hosted race run exhausted the original 15-minute API package budget. Hosted Linux
  verification is now split by suite, with a 25-minute per-package race budget. The wider browser
  run exposed failures in the existing collection Arrange and adaptive-player Speed journeys.
  The complete race and browser suites remain required for publication.
