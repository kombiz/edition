# Blockers

Checked on 2026-12-26 at `homelab` commit `2137898`. The goal and modules are in [V1.md](V1.md).
GitHub Issues are off here. Feature ideas are tracked elsewhere, so this page does not copy them.

## Outside this repo

None. The intaked delete route is live since 2026-12-24.

Upstream (`obra/edition`) is merged up to `1b8d6ba` (2026-12-24).

## Inside this repo: order of work

| Item | Needs first | Why |
|---|---|---|
| Live check of a Karakeep page | A phone share with a note | Verify one entry in Unread, the note above the text and the archive after reading. |
| Live check of **Remove from intaked** | A disposable copy the owner is willing to send and remove | Check that updating keeps one document and removing leaves none. |
| Live check of a reader app | A connected reader and a test list | Reading one page should archive it. Clearing the list should archive nothing. |

## Good to know

- The [full browser suite](../docs/releasing.md#2-keep-ci-small) runs on a copy of `homelab`. Check the test summary for retries even when the job is green.
- Migrations run in file name order, but only the ones not yet applied. On an existing database, upstream's `010` runs after the fork's `900` series. On a new one it runs before. Test both.
- Two feature PRs at once collide on migration numbers, `ACCEPTANCE.md` and `CHANGELOG.md`. Update from `homelab` just before merge.
