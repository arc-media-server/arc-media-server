#!/usr/bin/env bash
# GitHub's disposable Ubuntu runners only; published cloud environments use their
# saved prerequisites. Keep package signatures and the runner's source components.
set -euo pipefail

if [[ ${GITHUB_ACTIONS:-} != true || ${RUNNER_OS:-} != Linux ]]; then
  echo 'This helper is only for Linux GitHub Actions runners.' >&2
  exit 1
fi

# The runner's mirror+file source prefers Azure's HTTP mirror. Slow but continuous
# transfers there do not hit apt's inactivity timeout. Change that mirror list as
# well as direct sources, so later Playwright dependency installs benefit too.
shopt -s nullglob
for source in /etc/apt/apt-mirrors.txt /etc/apt/sources.list \
  /etc/apt/sources.list.d/*.list /etc/apt/sources.list.d/*.sources; do
  [[ -f "$source" ]] || continue
  sudo sed -E -i \
    -e 's@https?://azure\.archive\.ubuntu\.com/ubuntu([/[:space:]]|$)@https://archive.ubuntu.com/ubuntu\1@g' \
    -e 's@http://archive\.ubuntu\.com/ubuntu([/[:space:]]|$)@https://archive.ubuntu.com/ubuntu\1@g' \
    -e 's@http://security\.ubuntu\.com/ubuntu([/[:space:]]|$)@https://security.ubuntu.com/ubuntu\1@g' \
    "$source"
done

apt_options=(-o Acquire::Retries=2 -o Acquire::http::Timeout=20 -o Acquire::https::Timeout=20)
sudo apt-get "${apt_options[@]}" update
# Match the FFmpeg version in the Docker image, using Jellyfin's build for Ubuntu 24.04.
# The distro FFmpeg omits filters exercised by Arc's media integration tests.
scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT
chmod 755 "$scratch"
ffmpeg_version=8.1.3-2
package="jellyfin-ffmpeg8_${ffmpeg_version}-noble_amd64.deb"
curl --fail --silent --show-error --location --retry 3 -o "$scratch/$package" \
  "https://github.com/jellyfin/jellyfin-ffmpeg/releases/download/v$ffmpeg_version/$package"
echo "22e3bbb6ca67f4d7badb16ae4a3c677940b97cb76eb273af7d70f6cb2b9b62bf  $scratch/$package" | sha256sum -c -
sudo env DEBIAN_FRONTEND=noninteractive apt-get "${apt_options[@]}" \
  install -y --no-install-recommends build-essential "$scratch/$package"

media_bin=/usr/lib/jellyfin-ffmpeg
"$media_bin/ffmpeg" -version
"$media_bin/ffprobe" -version
"$media_bin/ffmpeg" -hide_banner -filters > "$scratch/filters"
grep -w tonemapx "$scratch/filters"
echo "$media_bin" >> "$GITHUB_PATH"
