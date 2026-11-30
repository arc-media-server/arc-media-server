# Native desktop launchers

The Windows installer starts Arc in the notification area and the macOS app puts Arc in the
menu bar. Both have commands to open the web UI and quit Arc. Windows offers optional startup
when the user signs in, following Plex's tray model. macOS uses the system Login Items settings.
Both packages use the Arc artwork from the repository. The release downloads remain a Windows
setup EXE and a macOS DMG.

The launchers use the existing user data directory. The server exits through its normal shutdown
path after the launcher's input pipe closes, including if the launcher itself closes unexpectedly.
Command-line and container launches still handle their usual stop signals.
Windows media-tool subprocesses use their existing pipes and start without console windows.

Server diagnostics continue to use the data directory's existing log archive. The launchers display
a native error for a failed launch or a nonzero server exit. The browser action uses Arc's default
loopback URL. This change uses the existing signing setup and does not require signing credentials.

The installer smoke checks verify the packaged server serves the web UI and shuts down cleanly
when the input pipe closes. Interactive tray and menu-bar controls still need a real desktop check.
