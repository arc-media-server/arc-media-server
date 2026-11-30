<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/brand/arc-logo-stacked-white.svg">
    <img src="docs/brand/arc-logo-stacked-black.svg" width="220" alt="Arc Media Server">
  </picture>
</p>

<p align="center">
  <strong>Your films, shows and home videos, organised and ready to watch.</strong>
</p>

<p align="center">
  <img alt="Status: alpha" src="https://img.shields.io/badge/status-alpha-0b7d72">
  <img alt="Licence: AGPL-3.0" src="https://img.shields.io/badge/licence-AGPL--3.0-7fdccd">
  <img alt="Built with Go" src="https://img.shields.io/badge/server-Go-00ADD8?logo=go&logoColor=white">
  <img alt="Web app in React" src="https://img.shields.io/badge/web%20app-React-61DAFB?logo=react&logoColor=black">
  <img alt="Docker for amd64 and arm64" src="https://img.shields.io/badge/docker-amd64%20%7C%20arm64-2496ED?logo=docker&logoColor=white">
</p>

<p align="center">
  <a href="#running-with-docker">Set up Arc Server</a> · <a href="#arc-apps">Find an Arc app</a>
  · <a href="https://arcmediaserver.org/">Website</a> · <a href="https://discord.gg/wtJKFSrkAP">Discord</a>
</p>

<p align="center">
  <img src="docs/screenshots/home.png" alt="Arc's home screen" width="900">
</p>

## What is Arc?

Arc is a media server you run on your own computer or home server. Add your movie, TV and
home-video folders, then browse and watch through the web app. Posters, metadata, episode
orders and watch history are kept in Arc's own data folder; your media stays untouched.

Arc uses automatic defaults and in-app settings, with no plugins to manage and no built-in
analytics or telemetry.

> **Alpha software.** The current focus is stability and release readiness. Start with the web
> app or explore the [Arc apps](#arc-apps). Keep backups of Arc's data folder. See the
> [roadmap](ROADMAP.md) and [release checklist](docs/ALPHA-CHECKLIST.md).

<table>
  <tr>
    <td width="50%"><img src="docs/screenshots/movie.png" alt="A film's page"></td>
    <td width="50%"><img src="docs/screenshots/show.png" alt="A show's page, with its episodes"></td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/screenshots/library.png" alt="Browsing a library"></td>
    <td width="50%"><img src="docs/screenshots/profiles.png" alt="Who's watching?"></td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/screenshots/watch-together.png" alt="Watch Together invitations on Home"></td>
    <td width="50%"><img src="docs/screenshots/dashboard.png" alt="The Dashboard: who's watching and how busy the server is"></td>
  </tr>
</table>

<sub>Artwork and details from <a href="https://www.themoviedb.org">TMDB</a>. Films and shows belong
to their owners; Arc doesn't include any media.</sub>

## Simple First

**🎞️ Your files stay yours.** Arc only ever reads your media. It never renames, moves, tags or
writes beside a file, so Sonarr, Radarr and everything else that depends on your folders keeps working.

**📺 Episode order without renaming files.** Keep file numbering separate from how a show is
watched. Administrators can choose provider orders such as aired, DVD or absolute, or arrange
one themselves. The display order is shared across profiles.

**▶️ Playback that adapts.** Direct-play compatible files, remux or convert when needed, and use
hardware encoding when available. Resume on another signed-in screen, choose audio/subtitles,
and skip intros and credits. Codec, HDR and casting support depend on the browser and device.

**👨‍👩‍👧 Made for a household.** Everyone gets a profile with their own home screen, watch history,
watchlist and recommendations. Kids' profiles only see what suits them, and friends can join with
an invite link and see only the libraries you share.

**Try Arc alongside Plex or Jellyfin.** In **Settings → Libraries & metadata → Import and sync**, use **Import…**
for a one-time copy or **Set up sync** to preview ongoing watched-status sync. Link an existing
Arc household profile to the Plex server owner's account or to each Jellyfin account you want
to sync. After you enable sync, watched and unwatched changes go both ways for matching movies
and episodes. Saved resume points are protected, and the settings show how many titles Arc
could match and which changes were skipped. Pause or disconnect at any time.

**🔍 A library you can repair.** Unmatched titles and unplaced episodes remain accessible.
Missing files are reported in Library Health, with their records and watch history retained;
unavailable media is excluded from normal playable listings.

**🛠️ Background work you can follow.** Scanning and matching run in the background. Scheduled
maintenance controls optional work, and Activity and Dashboard show progress and problems.

**🔌 An open API.** The server provides documented, versioned endpoints for the web app,
native clients and integrations. [Start building a client](docs/CLIENT-INTEGRATION.md).

## Arc apps

Connect these apps to your Arc server. Each repository has screenshots and installation instructions.

<table align="center">
  <tr>
    <td width="50%" align="center" valign="top">
      <a href="https://github.com/arc-media-server/arc-apple">
        <img src="https://raw.githubusercontent.com/arc-media-server/arc-apple/main/docs/screenshots/home.jpg" width="320" alt="Arc Home on Apple TV">
        <br>
        <strong>Arc for Apple</strong>
      </a>
      <br><sub>Apple TV, iPhone and iPad · tvOS and iOS 18+</sub>
    </td>
    <td width="50%" align="center" valign="top">
      <a href="https://github.com/arc-media-server/arc-android">
        <img src="https://raw.githubusercontent.com/arc-media-server/arc-android/main/docs/screenshots/home.jpg" width="320" alt="Arc Home on Google TV">
        <br>
        <strong>Arc for Android</strong>
      </a>
      <br><sub>Android TV, Google TV, phones and tablets · Android 8.0+</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center" valign="top">
      <a href="https://github.com/arc-media-server/arc-tv">
        <img src="https://raw.githubusercontent.com/arc-media-server/arc-tv/main/docs/screenshots/home.jpg" width="320" alt="Arc Home on a smart TV">
        <br>
        <strong>Arc for LG and Samsung TVs</strong>
      </a>
      <br><sub>LG webOS 4.5+ · Samsung Tizen 5.5+</sub>
    </td>
    <td width="50%" align="center" valign="top">
      <a href="https://github.com/arc-media-server/arc-roku">
        <img src="https://raw.githubusercontent.com/arc-media-server/arc-roku/main/docs/screenshots/home.jpg" width="320" alt="Arc Home in the Roku simulator">
        <br>
        <strong>Arc for Roku</strong>
      </a>
      <br><sub>Roku players and Roku TVs</sub>
    </td>
  </tr>
  <tr>
    <td colspan="2" align="center" valign="top">
      <a href="https://github.com/arc-media-server/arc-kodi">
        <img src="https://raw.githubusercontent.com/arc-media-server/arc-kodi/main/docs/screenshots/home.jpg" width="320" alt="Arc Home in Kodi">
        <br>
        <strong>Arc for Kodi</strong>
      </a>
      <br><sub>Kodi 19+</sub>
    </td>
  </tr>
</table>

The apps are in alpha, with availability and features varying by platform.

## Running on Windows or macOS

Get the Windows or macOS installer from [GitHub Releases](https://github.com/arc-media-server/arc-media-server/releases)
once the first release is published. Test builds are available through GitHub Actions. See the
[native installer instructions](docs/NATIVE-INSTALLERS.md).

## Running with Docker

The image at `ghcr.io/arc-media-server/arc-media-server` supports amd64 and arm64 and includes
FFmpeg. Use **`:release`** (also available as **`:latest`**) to follow verified releases once the
first versioned release is published. Use **`:develop`** to follow development builds.
See [image publishing and registry access](docs/IMAGE-PUBLISHING.md).

1. Copy [`docker-compose.yml`](docker-compose.yml) into a working folder. Replace the host media
   paths, review the time zone and choose the account IDs for your installation.
2. From that folder, pull and start the image:

   ```sh
   docker compose pull
   docker compose up -d
   ```

3. Open `http://<server-address>:8099` and create your administrator profile. Metadata-provider
   credentials are optional during setup and can be added later under **Settings → Libraries &
   metadata**. Matching needs access to the provider you choose for the library.
   For PostgreSQL setup on a remote Docker host, use the
   [protected setup connection](docs/RECOVERY.md#postgresql-setup-and-recovery).
4. Add libraries using the container paths, such as `/media/movies` and `/media/tv`, rather than
   the host's original paths.

[TMDB](https://www.themoviedb.org/settings/api) and [TheTVDB](https://thetvdb.com/api-information)
have their own access requirements. Arc does not supply provider keys. See
[provider requirements](docs/DISTRIBUTION.md), including TheTVDB project and licensing options.

### Storage, networking and hardware

- Persist `/config`: it holds Arc's database, artwork, uploads, backups, logs and certificates.
  Keep it on local storage; media can be on network shares. SQLite's live database should not
  be placed on a network filesystem.
- Arc normally runs as `PUID:PGID` (`1000:1000` by default; commonly `99:100` on Unraid). The
  entrypoint briefly uses root to prepare Arc's own config ownership and device groups before
  starting the server as that account. Media mounts stay untouched. Docker's `--user` / Compose
  `user:` is supported when config permissions and device groups are prepared already.
  See [container permissions](docs/CONTAINER-PERMISSIONS.md).
- Host networking is recommended on Linux. On Docker Desktop, remove `network_mode: host` and
  enable the example `ports: ["8099:8099"]` mapping instead. Bridge/VPN setups may need your LAN
  or VPN subnet added under **Settings → Access & devices → Network → Home networks**.
- Pass `/dev/dri` for Intel/AMD hardware encoding, or use the NVIDIA Container Toolkit; the
  Compose example includes both. Exposing a device alone does not guarantee encoder support.
- For a reverse proxy, forward `X-Forwarded-For` and `X-Forwarded-Proto` and configure its address
  under **Settings → Access & devices → Network → Trusted proxies**. Remote access also needs
  a reachable server address and appropriate router/proxy configuration.

### Backups and upgrades

Built-in backups cover the database. Before upgrading, stop Arc and copy the whole `/config`
folder somewhere safe; it also holds uploaded artwork and certificates. PostgreSQL installations
also need a current backup of the external database. Arc backs up the selected database before a
schema upgrade. The [recovery guide](docs/RECOVERY.md) covers both engines and how to roll back.

## Building from source

You need Go 1.27+, Node.js 24 LTS and `ffprobe`/`ffmpeg` on your path. The container uses pinned
Jellyfin FFmpeg 8.1.3; other builds may lack required hardware/HDR filters and are not covered by
that container's verification.

```sh
cd web && npm ci && npm run build && cd ..   # the web app is embedded in the binary
go run ./cmd/ams                                  # serves http://127.0.0.1:8099
```

- `-data <folder>` (or `AMS_DATA`) sets where Arc keeps its data (default `./data`).
- `ams -reset-password` sets a new admin password if you've forgotten it.
- `AMS_TMDB_API_KEY`, `AMS_TVDB_API_KEY`, `AMS_FFPROBE` and `AMS_LISTEN` override the app's
  settings, for containers.
- Troubleshooting: Settings › Maintenance & diagnostics turns on detailed logging for 2 hours
  and downloads redacted logs, request-stage snapshots and bounded runtime call stacks.
  `-debug` enables the same two-hour window at startup.

### Development

Start with the [shared development instructions](CLAUDE.md) for repository workflow, package
layout and build conventions. Changes go through pull requests.

- `cd web && npm run dev` serves the web app with hot reload, forwarding API calls to a running
  server.
- `go vet ./... && go test ./...` for the server. `cd web && npm run test:e2e` runs the browser
  journeys (Playwright Chromium) against a real server with generated clips, local metadata
  fixtures and a fresh temporary database each test, never your own data.
- `go run ./tools/testmedia -out ../ams-test-media` makes a small test library, including shows
  with tricky episode orders.
- UI text goes through react-i18next; see [translation](docs/TRANSLATION.md).
- [ROADMAP.md](ROADMAP.md) has the plan and [docs/READINESS.md](docs/READINESS.md) the release
  checklist.

The server is Go with SQLite (pure Go, no CGO). The web app is React, TypeScript, Tailwind CSS,
Radix UI, Motion and TanStack Query.

## API

The server exposes a documented REST API, with stable `/api/v1/...` paths,
Bearer tokens for apps and link codes for TVs. Start with the [client integration walkthrough](docs/CLIENT-INTEGRATION.md), also bundled at
`/docs/client-integration.html`. The endpoint reference is [docs/API.md](docs/API.md),
generated from the code, and a running server describes itself at `/api/openapi.json`.
See [artwork and collection automation](docs/AUTOMATION.md) for integration examples and
[remote quality](docs/REMOTE-QUALITY.md) for playback limits and upload measurements.

Useful integration guides:

- [Artwork palettes](docs/ARTWORK-PALETTES.md) for ambient backgrounds.
- [Watch Together](docs/WATCH-TOGETHER-API.md) room and playback coordination.
- [Original downloads](docs/DOWNLOADS-OFFLINE-API.md): server preparation, resumable transfer and
  offline bundles. Client download UI, offline progress sync and converted downloads remain
  separate work; these APIs alone do not make offline playback available in an app.

## Credits

Movie and TV information and images come from [TMDB](https://www.themoviedb.org) and
[TheTVDB](https://thetvdb.com), credited in About and matched-title pages.
This product uses the TMDB API but is not endorsed or certified by TMDB.
Skip markers can also come from [IntroDB](https://introdb.app) and
[TheIntroDB](https://theintrodb.org), subtitles from [OpenSubtitles.com](https://www.opensubtitles.com),
and critics' scores from [OMDb](https://www.omdbapi.com).

## Licence

Copyright © 2026 The Arc Media Server Authors.

Licensed under the [GNU Affero General Public License, version 3 only](LICENSE).
