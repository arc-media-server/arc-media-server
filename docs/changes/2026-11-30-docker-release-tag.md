# Explicit Docker release channel

Verified releases publish `:release` and its `:latest` alias from the same versioned Docker
image. Both tags can be restored by retrying publication for the current release. Development
builds continue to publish under `:develop` and its commit-specific tag.

Bash syntax, actionlint, and simulated release publication passed. The simulation verified
both aliases use the versioned image on first publication and after a failed promotion.
The first live promotion will exercise GHCR. Actions reports any promotion failure.
