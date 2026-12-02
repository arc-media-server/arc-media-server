# Separate image for the shared TV linking pilot

The pilot branch publishes amd64 and arm64 images using the same Docker build as Arc.
Pilot pushes and manual builds publish the moving `linking-pilot` tag and a commit-specific
`linking-pilot-<SHA>` tag. Normal development and release tags are outside the pilot branch's
publishing logic. A separate container and config directory keep test data independent.

The Cloudflare staging Worker should build from this branch so future staging changes can
deploy alongside a new pilot image. The pilot's existing settings and diagnostics still apply.
