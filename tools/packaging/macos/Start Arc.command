#!/bin/bash
set -euo pipefail
contents="$(cd "$(dirname "$0")/.." && pwd)"
# Finder launches Terminal without a shell profile. Also look in the standard Homebrew paths.
export PATH="$PATH:/opt/homebrew/bin:/usr/local/bin"
data_dir="$HOME/Library/Application Support/Arc Media Server"
printf '%s\n' 'Open Arc at http://127.0.0.1:8099 after it starts. Press Control-C here to stop it.'
exec "$contents/MacOS/ams" -data "$data_dir" -config none
