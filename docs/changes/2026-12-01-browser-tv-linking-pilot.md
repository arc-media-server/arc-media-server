# Browser-only pilot for TV linking

Add a staging-only page on the linking Worker that acts as a fresh TV. It displays the two
codes, waits for browser approval, confirms the offered HTTPS server and claims its session
directly. Testers can check the assigned profile, PIN unlock, visible libraries and sign-out
with no native app.

The pilot runs only when explicitly enabled on the Worker. It uses in-memory keys and session
state and leaves the existing Arc API and native apps untouched. It records no pilot data in
browser storage and adds no request payload or credential logging. Public deployment uses an
isolated Arc staging server and D1 database.
