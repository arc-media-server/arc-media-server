# Native installers for Windows and macOS

- Added a manual GitHub Actions workflow that builds the embedded web app and packages Arc Server
  as a per-user Windows x64 setup executable or a universal macOS drag-to-Applications disk image.
- The installed server runs in a console or Terminal and uses the same browser setup as the Docker
  build. Arc keeps data in each platform's per-user data folder, outside the program files.
- Workflow jobs exercise the installed server with scratch data and check its health and embedded
  JavaScript before uploading artifacts. The Windows job also checks that uninstall removes the binary.
- See the [installer instructions](../NATIVE-INSTALLERS.md) for FFmpeg and launch steps. Builds are
  for testing, with no Windows publisher signature or macOS notarisation.
- Build, installation and smoke failures are reported in Actions. Server logging is unchanged.

## Verification

- [Windows run](https://github.com/arc-media-server/arc-media-server/actions/runs/46404465676)
  installed the x64 executable, served the embedded web app, and checked removal with the uninstaller.
- [macOS run](https://github.com/arc-media-server/arc-media-server/actions/runs/46406562553)
  verified both architectures, mounted the disk image, copied the app, verified its ad hoc signature,
  and served the embedded web app from the copied server.
- Local production build, TypeScript, Go vet, cross-builds, Linux startup smoke and two Playwright
  setup journeys passed. The full Go suite reported API and FFmpeg test failures outside packaging.
  Physical-machine installation, desktop launch interactions and native playback were not tested.
