# Arc Media Server: instructions for Codex and other agents

Read `docs/AGENT-RULES.md` (shared rules) and `CLAUDE.md` (server rules and current status)
before starting work. Follow applicable directory instructions too.

Load reference documents only when relevant to the task; use the shared rules' context guidance.
- `docs/DEVELOPING.md`: machine setup, code layout, build/test details and implementation gotchas.
- `ROADMAP.md` and `docs/READINESS.md`: planning, milestone status and release verification.
- `docs/CODEX-CLOUD.md`: cloud startup, isolated verification and cross-device handoff; follow
  its startup instructions before running cloud development commands.

Start feature branches from `develop` and target it with `codex/...` pull requests. Promote to
`main` with a release PR. Never push changes directly to either branch. See
[the release workflow](docs/IMAGE-PUBLISHING.md) and the shared workflow and safety rules.
