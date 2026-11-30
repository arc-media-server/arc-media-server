#!/usr/bin/env bash
set -euo pipefail

if [[ ! -f release/version.txt || ! -f release/notes.md ]]; then
    echo 'Add release/version.txt and release/notes.md in the release PR.' >&2
    exit 1
fi

version="$(cat release/version.txt)"
component='(0|[1-9][0-9]{0,8})'
if [[ ! "$version" =~ ^$component\.$component\.$component$ ]]; then
    echo 'release/version.txt must contain a release version such as 0.1.0.' >&2
    exit 1
fi
if ! grep -q '[^[:space:]]' release/notes.md; then
    echo 'Write user-facing release notes in release/notes.md.' >&2
    exit 1
fi
printf '%s\n' "$version"
