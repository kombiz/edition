# Build and release Edition

Edition's homelab release path uses one GitHub CI job and a manual deploy. The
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

Keep the [existing `go-and-web` job](../.github/workflows/ci.yml) as the
merge check. It runs frontend typecheck and unit tests, Go and bridge tests,
the embedded build, the Compose port check, and the three browser smoke
journeys at desktop and mobile sizes. Its smoke output comes from a seeded
instance. The job retains browser artifacts on failure.

The production build uses the existing locked frontend dependencies and
Go version. `make build` names the two build steps, Vite and the embedded
Go binary. CI runs those steps. The production deploy builds with Docker
Compose. Keep full builds and suites on the runner during normal work.

Use a broader test when the change warrants it, for example a database
migration, authentication change, or a regression that smoke missed. Add
coverage for the failure that occurred. Keep the full browser suite outside
the per-PR check. The [full-suite workflow](../.github/workflows/e2e-full.yml)
is defined on `homelab`. GitHub dispatch and scheduling require it on the
default branch, which is the clean upstream mirror here. Use a suitable
runner for the full suite when needed, or configure the workflow separately
if the repo needs it regularly.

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
3. For a runtime change, run `[production].deploy_cmd` from the
   [release contract](../.repo-ready.toml). Merging alone does not deploy.
   Changes confined to documentation or agent instructions can merge
   without restarting Edition.
4. Run `[production].ref_cmd` and match the result to the planned merge
   SHA. Run `[stabilize].health_cmd` and `[stabilize].smoke_cmd`. Check that
   the affected flow works in production. For UI changes, use an authorized
   signed-in read-only check if the page requires it. If access is unavailable,
   record which live behavior remains unverified. The pre-deploy browser
   smoke run uses the seeded fixture on the CI runner.
5. Record the PR head, merge SHA, deployed SHA, check results, and the
   screenshot locations. Follow the CI run on the merge commit. Remove the
   merged task branch after CI and the required verification pass.

## 4. Recover from a failed release

Use the [homelab rollback runbook](../HOMELAB.md#rollback-on-utilityts)
and `[production].rollback_cmd` in the release contract. Recheck the
restored SHA, health, and smoke. A timeout or lost connection leaves the
outcome unknown. Check what is running before retrying or rolling back.
If a migration affects rollback, verify a restorable database backup and
the migration recovery plan before deploying.
