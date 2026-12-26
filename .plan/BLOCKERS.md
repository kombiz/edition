# Blockers

Checked on 2026-12-25 at `homelab` commit `0c6dd36`. The goal and modules are in [V1.md](V1.md).
GitHub Issues are off here. Feature ideas are tracked elsewhere, so this page does not copy them.

## Outside this repo

None. The intaked delete route is live since 2026-12-24.

Upstream (`obra/edition`) is merged up to `1b8d6ba` (2026-12-24).

## Inside this repo: order of work

| Item | Needs first | Why |
|---|---|---|
| Live check of a Karakeep page | The owner reads one page from their list | Archiving (#54) and notes (#59) are live, but no real page has used them. |
| Live check of **Remove from intaked** | The owner removes one real copy | Both sides are live. Success shows **Removed from intaked**. |
| Live check of a reader app | The owner connects one, if they want it | Reader sync came with the upstream merge. Reading one page there should archive it in Karakeep. |

## Good to know

- Migrations run in file name order, but only the ones not yet applied. On an existing database, upstream's `010` runs after the fork's `900` series. On a new one it runs before. Test both.
- Two feature PRs at once collide on migration numbers, `ACCEPTANCE.md` and `CHANGELOG.md`. Update from `homelab` just before merge.
