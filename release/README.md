# Release inputs

Each release PR supplies these two files.

- `version.txt` contains the new version, for example `0.1.0`. The workflow creates version
  tag `v0.1.0` after the build and verification jobs pass.
- `notes.md` contains the Markdown shown on GitHub Releases. Describe the changes users will
  notice, any upgrade steps, and known limitations.

See the [branch and publishing workflow](../docs/IMAGE-PUBLISHING.md).
