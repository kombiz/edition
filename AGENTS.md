# Edition Agent Guidelines

Edition is a single-user, self-hosted editorial feed reader written in Go (pure-Go SQLite via `modernc.org/sqlite`, `CGO_ENABLED=0`) and React + TypeScript + Tailwind CSS v4 (`web/`), embedded into one binary with `-tags embed`.

## Changelog and Release Notes (Required)

Edition renders **Settings -> Releases** directly from the repository root `CHANGELOG.md` (bundled offline via Vite `?raw` import). Keep `CHANGELOG.md` updated as you work:

- **When to add an entry:** Add a concise bullet whenever you ship a user-facing feature, UI or UX change, CLI command, configuration change, or bugfix. Skip pure internal refactors, test-only tweaks, and WIP checkpoints.
- **Where to put it:** Add bullets under the top `## YYYY-MM-DD: Short title` section if today's date already has a heading, or add a new dated heading at the top of `CHANGELOG.md` (strictly newest date first). Always use a dated heading rather than `## Unreleased`; `changelog.test.ts` rejects non-dated `##` headings so entries cannot be silently hidden from the UI.
- **Required format (parsed by `web/src/lib/changelog.ts`):**
  ```markdown
  ## YYYY-MM-DD: Short release title

  ### Added
  - **Feature name:** Short plain-English summary for a reader.

  ### Changed
  - **Behavior change:** What changed and why it helps.

  ### Fixed
  - **Bug fixed:** What was broken and what works now.
  ```
- **Style:** Write for a human reader, lead with what changed in plain English, use inline `**bold**` and `` `code` `` sparingly, and avoid emdashes (`—`).
- **Verify:** Run `npm --prefix web test -- --run src/lib/changelog.test.ts` to confirm `CHANGELOG.md` parses cleanly and stays ordered newest-first.

## Build and deploy

Follow the [release runbook](docs/releasing.md) for changes targeting `origin/homelab`.
Run the focused regression test and the affected vet or typecheck before pushing.
Use the CI `go-test`, `web-test`, and `e2e-smoke` jobs for the full build, test, and smoke gate.

For any UI change, follow the `e2e-journeys` skill and update [ACCEPTANCE.md](ACCEPTANCE.md).
Use `test:e2e:smoke` for the per-PR journeys and `test:e2e` for the full browser suite.
Before deploying, verify the changed flow and save a PNG of the result from the
seeded preview. Include desktop and mobile when both are affected. Record the
tested SHA, viewport, and image path in the release evidence.

Use a GitHub PR and the exact-head merge gate. Run the deploy, ref, health, and
smoke commands from [.repo-ready.toml](.repo-ready.toml). Preserve the SQLite volume.
