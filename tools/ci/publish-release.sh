#!/usr/bin/env bash
set -euo pipefail

version="$(bash tools/ci/release-version.sh)"
tag="v$version"
revision="${GITHUB_SHA:?Missing workflow revision}"
repository="${GITHUB_REPOSITORY:?Missing GitHub repository}"
image="${IMAGE:?Missing prepared Docker image}"
digest="${DIGEST:?Missing prepared Docker digest}"
assets=(
    release-assets/arc-media-server-windows-x64.exe
    release-assets/arc-media-server-macos-universal.dmg
)
for asset in "${assets[@]}"; do
    test -s "$asset"
done
if [[ "$image" != "ghcr.io/${repository,,}" || ! "$digest" =~ ^sha256:[0-9a-f]{64}$ ]]; then
    echo 'Invalid prepared Docker image or digest.' >&2
    exit 1
fi

# Reject old workflow reruns before they can publish or move the release channel.
require_current_main() {
    local main_revision
    main_revision="$(git ls-remote --exit-code origin refs/heads/main | cut -f1)"
    if [[ "$(git rev-parse HEAD)" != "$revision" || "$main_revision" != "$revision" ]]; then
        echo 'Release publication requires the current main commit.' >&2
        exit 1
    fi
}
require_current_main

remote_tag="$(git ls-remote origin "refs/tags/$tag" "refs/tags/$tag^{}")"
if [[ -n "$remote_tag" ]]; then
    tagged_revision="$(awk 'END {print $1}' <<< "$remote_tag")"
    if [[ "$tagged_revision" != "$revision" ]]; then
        echo "$tag already identifies a different commit. Set a new release version." >&2
        exit 1
    fi
else
    git push origin "$revision:refs/tags/$tag"
fi

# Listing releases includes drafts when authenticated with write access.
release="$(gh api --paginate "repos/$repository/releases" |
    jq -c --arg tag "$tag" '.[] | select(.tag_name == $tag) | {draft}')"
if [[ -z "$release" ]]; then
    gh release create "$tag" --verify-tag --draft --title "Arc Server $tag" --notes-file release/notes.md
    release='{"draft":true}'
fi
if [[ "$(jq -r '.draft' <<< "$release")" == true ]]; then
    gh release upload "$tag" "${assets[@]}" --clobber
    docker buildx imagetools create --tag "$image:$tag" --tag "$image:$revision" "$image@$digest"
    require_current_main
    gh release edit "$tag" --notes-file release/notes.md --draft=false --latest
fi

# Use the versioned release image, including on a retry after GitHub publication.
require_current_main
docker buildx imagetools create --tag "$image:release" --tag "$image:latest" "$image:$tag"
