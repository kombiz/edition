# Writing release notes

**Settings -> Releases** shows the root `CHANGELOG.md`. The web build bundles the file, so it also works offline.
The parser is `web/src/lib/changelog.ts`.

## When to add a bullet

Add one for a feature, a visible UI change, a CLI command, a setting or a bug fix.
Skip refactors, test-only changes and unfinished checkpoints.
In a stack of PRs, add it in the last PR. Parallel edits to the top heading conflict.

## Where

Put it under today's heading at the top. If there is none, add one. Newest date first.
Do not use `## Unreleased`. The test rejects any `##` heading without a date.

```markdown
## YYYY-MM-DD: Short release title

### Added
- **Feature name:** Short plain-English summary for a reader.

### Changed
- **Behavior change:** What changed and why it helps.

### Fixed
- **Bug fixed:** What was broken and what works now.
```

## Style

Say what changed first, in plain words for a reader. Use `**bold**` and `` `code` `` sparingly. Do not use em dashes.

## Check

```sh
npm --prefix web test -- --run src/lib/changelog.test.ts
```
