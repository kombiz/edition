# Build and release Edition

Edition's homelab release path uses one GitHub CI workflow and a manual deploy. The
release branch is `homelab` on `origin` (`kombiz/edition`). The `main` branch
mirrors `obra/edition`. Plan and land homelab changes through a PR to `homelab`.

## 1. Build and check the change

- Start from the current `origin/homelab` in the task worktree. Identify the
  reader action that changes and the expected result. Keep fork features
  opt-in. Check the existing behavior with the flag off and the new behavior
  with it on.
- Run the focused test for the change before pushing. For Go, run the affected
  package and regression test with `go test -race`, plus `go vet` for that
  package. For the web app, use `npm --prefix web run typecheck` and the affected
  Vitest spec. For docs or agent rules, check the links and commands you
  changed. Run `git diff --check` for every PR.
- For UI changes, update the matching [acceptance journey](../ACCEPTANCE.md).
  Exercise the changed flow with seeded data. Verify desktop and mobile if
  the change affects both. Look at the rendered result before approving it
  for deployment.

### Screenshot evidence

Capture the changed UI **before deployment**, at the reviewed revision. Show
the state that proves the flow works, such as the open Connections drawer.
For a visual regression, capture the same state before and after the fix.
Start the existing Playwright fixture in a permitted build environment:

```sh
node web/scripts/e2e-server.mjs
```

Open `http://127.0.0.1:4173` in the preview and capture the relevant state.
Supply `EDITION_E2E_BIN` with the path to a prebuilt embedded binary from
the same revision to skip rebuilding. The normal Playwright config saves
screenshots on failure. Capture passing UI evidence in the preview at
`1280 × 800` and `390 × 844` when both layouts are affected.

Save PNGs in the T3 browser artifacts or under
`~/.cache/agent-tmp/<task>/`. Record the tested SHA, viewport, state,
and image path in the release evidence. Share the images with the operator.
Keep private feeds, account data, and credentials out of screenshots and
out of public PR attachments. For a change with no visible UI impact, record
the test result in place of an image.

## 2. Keep CI small

Keep the four jobs in the [CI workflow](../.github/workflows/ci.yml) as the
merge check. All four must pass:

- `go-test` runs the Go and bridge tests and the Compose port check.
- `web-test` runs the frontend typecheck and unit tests, at the same time.
- `image-build` builds the production images with the same Compose files as the
  deploy, and starts the Edition binary once. It runs beside the first two.
- `e2e-smoke` starts after the other three pass. It makes the embedded build and runs the
  browser smoke journeys at desktop and mobile sizes against a seeded instance.
  It retains browser artifacts on failure. If an earlier job fails, it shows as
  skipped. Treat that as a failure.

The production build uses the existing locked frontend dependencies and
Go version. `make build` names the two build steps, Vite and the embedded
Go binary. CI runs those steps. The production deploy builds with Docker
Compose. Keep full builds and suites on the runner during normal work.

When one feature needs several PRs, target them at `stack/<ID>/<slug>`, cut
from `origin/homelab`. Those PRs run the light `stack-check` job, which has no
embedded build or browser tests. Open one combined PR from the stack to
`homelab`. It runs all four jobs and needs its own review. Deploy once, after
that PR merges.

Use a broader test when the change warrants it, for example a database
migration, authentication change, or a regression that smoke missed. Add
coverage for the failure that occurred. Keep the full browser suite outside
the per-PR check. The [full-suite workflow](../.github/workflows/e2e-full.yml)
runs when a branch named `e2e-full/<name>` is pushed. GitHub scheduling and
manual runs need the default branch, which is the clean upstream mirror here.

- **Weekly:** the T3 scheduled task **Edition: weekly full browser suite** pushes
  `e2e-full/weekly` from `homelab` each Monday at 06:00 Central. It reads the
  result, deletes the branch and reports a failure in its T3 thread.
- **By hand:** run it after a large change, such as an upstream sync. Delete the
  branch when the run ends.

A failed run shows the tested commit and where to look in its GitHub summary.

```sh
git push origin origin/homelab:refs/heads/e2e-full/homelab
gh run list -R kombiz/edition --workflow e2e-full.yml
git push origin --delete e2e-full/homelab
```

## 3. Merge and deploy

1. Use a GitHub PR to `homelab` with the focused proof and the screenshot
   evidence when applicable. Confirm the exact PR head has green CI and
   the required independent review. Use the established `full-send` merge
   gate. Git access and GitHub API access are separate. If API access fails,
   keep work on the task branch and resolve access through the existing
   forge workflow.
2. Verify the merge on GitHub and fetch `origin/homelab`. Confirm the
   reviewed head is in the merge. Record the planned merge SHA and the
   currently deployed SHA. Check that the production checkout is clean
   and that the target still points to the planned merge before starting.
   Run one Edition deployment at a time.
3. For a runtime change, run `[production].deploy_cmd` from the repo root. It
   is in the [release contract](../.repo-ready.toml). Merging alone does not deploy.
   Changes confined to documentation or agent instructions can merge
   without restarting Edition.
4. The deploy makes a checked database backup first. Record the file name after
   `backup ok`. Edition stays up during the copy, which takes about half a minute.
   If the backup fails, the command stops with exit code `126` and deploys
   nothing. Fix the cause and deploy again. Do not run `rollback_cmd`: it would
   take the healthy release back one version.
   The copies are in `/opt/backups/edition` on `utility.ts`, about 1.5 GB each.
   The newest 7 stay (`KEEP` in `scripts/backup-db.py`). Older ones are deleted
   only after the new copy passes its checks. Only names like
   `edition-20261226T053014Z.db` are deleted. To keep a copy for good, rename it.
   `[production].backup_cmd` makes a backup without a deploy.
5. Run `[production].ref_cmd` and match the result to the planned merge
   SHA. Run `[stabilize].health_cmd` and `[stabilize].smoke_cmd`. Check that
   the affected flow works in production. For UI changes, use an authorized
   signed-in read-only check if the page requires it. For Weekly briefing, use
   the [signed-in API check](#signed-in-api-check). If access is unavailable,
   record which live behavior remains unverified. The pre-deploy browser
   smoke run uses the seeded fixture on the CI runner.
6. Record the PR head, merge SHA, deployed SHA, check results, the backup
   file, and the screenshot locations. Follow the CI run on the merge commit. Remove the
   merged task branch after CI and the required verification pass.

### Signed-in API check

This check asks production for `GET /api/weekly-briefing` as an approved
client. Run it from the repo root when the owner is available to approve it:

```sh
go run ./cmd/edition-check
```

1. The command prints an approval link. The owner opens it in a browser that
   is signed in to Edition, matches the code, and selects **Approve device**.
   The link expires after 10 minutes.
2. The command makes one read and prints the report. It exits `0` when every
   line passes and `1` on any failure. An empty briefing passes.
3. The owner revokes **Weekly briefing check (one-off)** in
   **Settings → Capture → API tokens**.

```text
request: ok (HTTP 200)
shape: ok
stories: 12
repeated IDs: none
```

The report can be shared. It holds the status, field names, the story count,
and any repeated `kind id` pair. It never holds story content or the token.
The same ID under `article` and `cluster` is two different stories.

**What the approval grants.** Edition has no read-only or expiring token. An
approved device gets a normal API token. It can read and change reader data,
including feeds, topics, follows, prompts, read state, and saved stories. It
cannot reach passwords, passkeys, other tokens, or social source settings, and
it cannot revoke itself. The command keeps the token in memory, sends it only
to the briefing route, and drops it on exit. Do not use `edition auth login`
for this check, because that command saves the token to a file.

**What it covers.** The check covers the authenticated API. It does not load
the web app or use a browser session. Report the signed-in browser flow as
unverified unless someone opens **Weekly briefing** in production. Use `-url`
to check another Edition server.

## 4. Recover from a failed release

Use the [homelab rollback runbook](../HOMELAB.md#rollback-on-utilityts)
and `[production].rollback_cmd` in the release contract. Recheck the
restored SHA, health, and smoke. A timeout or lost connection leaves the
outcome unknown. Check what is running before retrying or rolling back.
If a migration affects rollback, restore the backup from step 4. The runbook has
the restore steps.
