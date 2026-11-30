# Rejoin the server release branch histories

The initial workflow PRs landed as separate squash commits on main and develop. Merge main
into develop so the promotion PR can use a common history. The existing release-channel
implementation on develop supplies the resolved file contents.

The release version and notes are unaffected. Bash syntax, actionlint, the simulated Docker
publication and retry check, and a local test merge in both directions passed. This change
only reconciles branch history and has no runtime logging.
