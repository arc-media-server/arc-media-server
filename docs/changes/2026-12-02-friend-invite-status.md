# Show friend invite status in Profiles

The owner can see who joined, which invites are pending or expired, and the libraries
each friend can access. A pending invite shows its deadline and a **Replace invite**
action. An expired invite offers **New invite**. A joined friend keeps their password
reset action. Replacing an invite refreshes the Profiles list and consumes no password
or session.

The existing administrator-only list adds the optional `invite_expires_at` timestamp.
It uses the existing database field, keeps the original profile fields and exposes
neither invite tokens nor hashes. Client documentation explains the browser invite
and the HTTPS Android app handoff as separate steps. No new logs or storage schema.
