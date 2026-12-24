# Blockers

Checked on 2026-12-24 at `homelab` commit `6a438ef`. The goal and modules are in [V1.md](V1.md).
GitHub Issues are off here. Feature ideas are tracked elsewhere, so this page does not copy them.

## Outside this repo

| Blocker | Who or what must move | Link | Blocks | Cleared when |
|---|---|---|---|---|
| The intaked delete route is merged but not released | intaked must release it | No public link | Module "intaked link": **Remove from intaked** | Removing a real copy shows **Removed from intaked**, not "Intaked doesn't support removing documents yet" |

Upstream (`obra/edition`) being 15 commits ahead is not a blocker. The sync can start at any time.

## Inside this repo: order of work

| Item | Needs first | Why |
|---|---|---|
| #59 Karakeep notes beside a page | Nothing outside its own review | Its CI is green. It adds no migration. |
| Live check of **Remove from intaked** | The intaked release | Edition's side is merged (#58). It cannot succeed until the route is live. |
| Fix the J7 order failure | Nothing | The failure is in the test run, not in a reported user bug. |
| Run the full browser suite on `homelab` | The J7 fix | A full run is likely to fail for a known reason. The schedule also needs another trigger, because the default branch is the upstream mirror. |
| Backup command in the release steps | Nothing | Rollback restores code only. |
| Upstream sync PR | The backup command | It brings migration `010_offline_reader.sql`, which adds tables, columns and triggers on the main article table. |
| Upstream sync PR: read state | A rule for list reads from reader apps | Do it in the same PR. `OfflineRead` sets `read_story`. `SetReaderState` clears it on unread, and sets it on read only when the rule says the story was really read. One test each. |

## Good to know

- Migrations run in file name order, but only the ones not yet applied. On an existing database, upstream's `010` runs after the fork's `900` series. On a new one it runs before. Test both.
- Two feature PRs at once collide on migration numbers, `ACCEPTANCE.md` and `CHANGELOG.md`. Update from `homelab` just before merge.
