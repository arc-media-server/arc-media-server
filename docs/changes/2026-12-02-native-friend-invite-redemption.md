# Open Arc after accepting a friend invite

The normal server invite lets the friend create a password in their browser.
On Android, the confirmation screen offers **Watch here** and **Open in Arc**.
A tap in a compatible browser targets the Arc package and hands off the server
origin and a new, one-use code. A browser fallback takes the friend back to the
confirmation screen. The owner shares their server's normal link.

The server issues the code only to the signed-in friend browser over HTTPS.
It stores a hash in memory for two minutes. A new code supersedes the previous
one for that browser. The app exchanges it directly over HTTPS for a named friend
device session. Redemption checks whether that browser session is still active.
The original invite, password and browser session token stay out of the app link.
There is no hosted launcher or new logging. Devices already signed in keep their
current session until a new one is accepted.
