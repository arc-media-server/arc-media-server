# Native Arc Server installers

Download release installers from [GitHub Releases](https://github.com/arc-media-server/arc-media-server/releases).

For a test build, the **Native installers** GitHub Actions workflow builds the server and its
embedded web app.
Run it from the **Actions** tab and download the artifact for your platform from the completed run.
Extract the GitHub artifact ZIP to get the installer. These are test builds associated with the
commit listed on the run.

## Windows

1. Run `arc-media-server-windows-x64.exe`. It installs for the current user.
2. Select **Start Arc Media Server** at the end of setup or from the Start menu.
3. Find the Arc icon in the taskbar notification area (check the hidden icons menu if needed).
   Right-click it and choose **Open Arc in browser**. You can also use the Start menu shortcut.

Arc runs in the background during your Windows session. To start it automatically, enable
**Start Arc when I sign in** from its tray menu. Choose **Quit Arc** to stop the server before
reinstalling or uninstalling. If you still have a console window from an older installation,
press **Ctrl+C** there before upgrading.
Windows keeps the server data in `%LOCALAPPDATA%\Arc Media Server` separately from the program.
The installer does not have an Authenticode signature yet, so Windows may display a publisher or
SmartScreen prompt.

## macOS

1. Open `arc-media-server-macos-universal.dmg` and drag **Arc Media Server** to **Applications**.
   The same app contains builds for Apple silicon and Intel Macs.
2. Open **Arc Media Server** from Applications. Arc runs in the background with an icon in the menu bar.
3. Click the icon and choose **Open Arc in browser**.

To start Arc automatically, add it under **System Settings → General → Login Items**.
Choose **Quit Arc** from the menu bar to stop the server before replacing the app or dragging
it to the Trash. If Arc is still running in Terminal from an older installation, press
**Control+C** there before upgrading. Arc keeps the server data in
`~/Library/Application Support/Arc Media Server`, outside the app bundle.
This build uses ad hoc signing and has no Apple notarisation. Gatekeeper may require approving
the downloaded app under **System Settings → Privacy & Security**.

## First setup and playback

Create your administrator profile at [http://127.0.0.1:8099](http://127.0.0.1:8099) and add your
media folders using their paths on the host. The menu opens the default address. If you change
Arc's port, use that port in your browser. To connect an Arc client on another device, enable local-network access in Arc's server
settings and use the computer's LAN address. The computer and the Arc server need to stay running.

Install FFmpeg and FFprobe for media analysis and conversion. On Windows, use
`winget install Gyan.FFmpeg`. On macOS, use `brew install ffmpeg` if you use Homebrew.
Restart Arc after installing them.
