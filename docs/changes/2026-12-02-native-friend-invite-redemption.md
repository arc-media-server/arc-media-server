# Open HTTPS friend invites in an Android app

The Android browser can hand an invite off through the Arc launcher. The fragment
carries the original HTTPS invitation and is omitted from network requests to
the launcher. A recipient can still accept directly in the browser.

A valid lookup advertises app redemption. A device can supply its name when
accepting and receive the existing friend device token response. App redemption
requires direct HTTPS or HTTPS reported by a trusted proxy. Browser redemption
keeps its cookie response. Reuse and expiry follow the existing single-use rules.

A focused test covers HTTPS, rejection of HTTP before consuming the invite, the
named friend session and replay. No new token or password logging is added.
