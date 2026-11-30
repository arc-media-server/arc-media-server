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
