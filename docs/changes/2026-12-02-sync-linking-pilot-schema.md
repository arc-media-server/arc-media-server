# Update the device-linking pilot to the current development schema

Bring the development migrations, including episode-order season artwork (0081),
into the pilot image. The pilot still publishes as `linking-pilot` and keeps shared
device approval, QR scanning and LAN hints. After accepting an invite, friends can
link a TV from the new welcome screen alongside the web and Android app options.

Use the refreshed image with an existing development database. The normal schema
checks and upgrade backups still apply.

Verified with an isolated SQLite database created by the current development
build, plus six browser journeys covering friend invites and shared TV linking.
No live server or physical device was used.
