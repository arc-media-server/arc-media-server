# Share an Android app invite from Profiles

An invitation with a public HTTPS address can be copied as an Android App Link.
The toggle keeps the original choice available in the same dialog. Both forms
use the same one-time invite, and the address check still tests the owner's Arc
address. The launcher URL keeps the original link in its fragment so its token
stays out of HTTP requests to the launcher.

The Android app and launcher can handle the same link. A browser visitor can
continue to the original server. Deploy the launcher before merging this option.
There are no changes to server-side invite data or logging.

The phone-width browser test checks that switching to the Android link preserves
the original destination, has an empty query string, and can switch back.
