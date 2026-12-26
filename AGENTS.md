# Edition: agent guide

Edition is a single-user, self-hosted news reader: a Go server with SQLite and a React app in `web/`, shipped as one binary.
This fork adds story keeping, tags, pins and export connectors.

## Branches

- Start from `origin/homelab` and open PRs to `homelab`. It is the released branch.
- A feature with several PRs goes through one `stack/<ID>/<slug>` branch and one combined PR. PRs into a stack run only the light `stack-check` job.
- Never commit to `main`. It is a fast-forward mirror of upstream, and also the GitHub default branch.
- Pass `-R kombiz/edition --base homelab` to `gh pr create`. In a fork, `gh` can pick upstream.
- Bring upstream in with a merge PR. Do not rebase `homelab`. Keep the `github.com/obra/edition` Go module path.

## Checks

- Go: `go vet ./...`, then `go test -race -count=1 ./internal/<package>`
- `ai-bridge/` is its own Go module. Run its checks from that folder; the root `./...` skips it.
- Web: `npm --prefix web run typecheck`, then `npm --prefix web test -- --run <spec>`
- The gate is four CI jobs: `go-test`, `web-test`, `image-build` and `e2e-smoke`. A skipped `e2e-smoke` is a failure. No branch protection enforces this, so check it yourself.
- CI runs only the `@smoke` journeys. The full suite runs weekly (`docs/releasing.md`). When you touch another journey, run its spec: `npm --prefix web run test:e2e -- tests/e2e/<spec>`.
- For a UI change, update `ACCEPTANCE.md` and save a screenshot from the seeded server before release.

## Traps

- A fork feature needs an `EDITION_FEATURE_*` setting that is off by default. Add it to `internal/config/features.go`, `web/src/state/features.ts`, `.env.example` and `HOMELAB.md`. Turn it on for production in `compose.homelab.yaml`. A stock install must not change.
- Number fork migrations from 900 up. Upstream owns the low numbers. Take the next free number just before merge, because parallel PRs collide.
- List each new table or column in `cmd/pg2sqlite`, or its schema test fails.
- `is_read` is not proof that someone read a page. Any code that marks one story read or unread must also set `read_story`. The Karakeep archive depends on it. Marking a list or **Mark all read** must never set it.
- `web/public/sw.js` caches API GET responses for offline use. Exclude any route that returns private notes or data from another service.
- Never send the reader's notes or tags to intaked. Never log or show feed addresses: some hold a secret.
- Put new API calls in `web/src/api/<area>.ts` and new state in its own file. `App.tsx`, `readerStore.ts`, `stream.go` and `app.go` are already too large.

## Release

- A merge does not deploy. Follow `docs/releasing.md`. Its commands are in `.repo-ready.toml`.
- Deploy takes the tip of `homelab`, not a chosen commit. Run one release at a time and check the tip first.
- Migrations run at startup. Rollback restores code only, never the database. `deploy_cmd` makes a checked backup first. If it exits `126`, nothing was deployed: do not run `rollback_cmd`.
- Never run `docker compose down -v`. It deletes the reader's database.

## Read when needed

- User-facing change: add a bullet to `CHANGELOG.md` (rules in `docs/changelog.md`). The app shows this file in Settings.
- Settings, connectors, upstream sync and rollback: `HOMELAB.md`.
- What to build next: `.plan/V1.md` and `.plan/BLOCKERS.md`.
