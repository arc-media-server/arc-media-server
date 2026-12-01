# Empty trash

Web library browsing shows catalogued movies and shows whose media files are
missing with an **Unavailable** badge. A scan can make the title available again
when it finds the file at its expected path.

Empty trash removes missing-file records and titles with no remaining present
files. Their current watched state, resume position and edits are removed. Past
viewings stay in history. A title with a present file is kept. Arc never deletes
or changes media files.

## Manual cleanup

An administrator can use **Manage libraries → library actions → Empty trash…**, or
**Library Health → Missing files → Remove All…**. Each uses the same confirmation.
Cleanup shares the library's exclusive work slot and requires a safety database
backup. Before backup and again before deletion, Arc verifies the configured
folders are readable and checks missing paths that still belong to a configured
folder. If a file returned or a path cannot be checked, Arc asks for a scan and
removes nothing. An intentionally emptied readable folder can be cleaned up
through this library-specific action.

**Settings → Maintenance → Empty trash automatically → Run now** checks all
libraries using the automatic safeguards below. It can be run with automatic
cleanup turned off. Busy libraries and libraries without current scan proof
are skipped.

## Optional automatic cleanup

First-time setup turns on automatic cleanup for new servers. Existing servers
keep their current choice. To review missing titles manually, turn the setting
off under **Settings → Maintenance → Empty trash automatically**. Turning it off
saves immediately. Turning it on again requires confirmation.

When enabled, the worker checks once a minute, only during the server-local maintenance window
and while playback/discovery/foreground library work is quiet. It is independent of whether
metadata refresh or ordinary automatic backups are enabled. Safety backups remain mandatory.

A library is eligible only after a successful, complete discovery scan in this server lifetime:

- Every root and walked directory was reachable; file-recording failures also prevent eligibility.
- Partial, failed, cancelled or subsequently stopped scans invalidate earlier eligibility.
- The configured roots must still match the completed scan, in the same order.
- Every root must be readable and contain a readable, known present regular file with its saved
  size. A readable but empty mount directory is insufficient. Legitimately empty roots therefore
  require manual review/confirmation instead of automatic cleanup.
- Files marked missing must still be absent. If a file returns, scan again to reconcile it.
- Scheduling, cancellation, roots and missing-file absence are checked again after backup,
  immediately before the store's transactional deletion.

Restarting Arc discards eligibility; a fresh complete scan is required. Successful cleanup
consumes eligibility, including a pass with nothing missing. No database migration or media
marker files are needed. Watch history and manual edits are otherwise preserved.

Activity records successful removals with library, title/file counts and a bounded sample of
up to five title names. Backup/deletion failures appear in Activity; unsafe automatic skips
leave records intact. Counts concern database records, not deleted files. Existing Activity
retention and safety-backup retention still apply; this is not a permanent audit archive.

## Validation and limits

Focused tests cover the real manual API backup and its pre-deletion contents, access controls,
backup failure, cancellation, lease exclusion, partial/cancelled scans, restart, root changes,
multiple roots, an empty mount point, roots disappearing during backup, returned files and
maintenance/playback gating. Browser journeys cover confirmation/Cancel/Retry, a persisted choice,
phone geometry, actual generated-fixture deletion, backup presence and Activity results.
See READINESS for actual results, including any corrected test assertions.

All local checks use temporary databases and generated/synthetic media. Actual owner-server
mount behavior, unplugging storage and physical power-loss recovery remain owner checks.
Filesystem availability can change after its final check; checks and the database transaction
cannot make a remote filesystem atomic. A saved readable anchor is conservative evidence of
availability, not verification of a particular physical disk. Leave automation Off when unsure.
