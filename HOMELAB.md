# Homelab Edition Fork (`kombiz/edition`)

## Branch layout
- `main` — clean mirror of `upstream/main` (`obra/edition`). Never commit custom changes here.
- `homelab` — personal branch deployed on `utility.ts:/opt/stacks/edition`.

## Customizations on `homelab`
1. **Front Page readability:** `Top Stories` heading above the blurb, crisper `.edition-prose` list/strong styling, and wrapping safety on desktop action bars.
2. **Social `Most shared` filter:** Native `6h` / `24h` / `7d` most-shared sort on the Social stream.
3. **Living Story Archive:** Capture tracks stories and refreshes their dossiers in local Markdown and Karakeep. The dossier includes sources, social voices, and previous coverage when available. Retention keeps tracked articles, all articles in tracked clusters, and their attached posts.
4. **Homelab wiring (`ai-bridge/`, `compose.homelab.yaml`):** LiteLLM bridge sidecar + Infisical `/etc/edition/edition.env` (`EDITION_LITELLM_API_KEY` and `EDITION_KARAKEEP_API_KEY`).

## Optional features and export destinations

On a stock install, **Most shared** and **Capture** are off. The homelab overlay
opts in to **Most shared**, Markdown under `/data/tracked-stories`, full source
text, and Karakeep list mode. The bridge gets its LiteLLM key from
`/etc/edition/edition.env`. Edition sends the `bridge-managed` placeholder to
the local bridge.

| Environment variable | Default | What it controls |
| --- | --- | --- |
| `EDITION_FEATURE_SOCIAL_MOST_SHARED` | `false` | Shows Most shared in Social Links. |
| `EDITION_FEATURE_STORY_ARCHIVE` | `false` | Enables Capture and tracking without an export destination. A configured exporter also enables Capture. |
| `EDITION_ARCHIVE_DIR` | Empty | Writes Markdown dossiers to this path. |
| `EDITION_ARCHIVE_FULL_TEXT` | `false` | Includes up to 100,000 runes of cleaned text per source in each dossier. The default uses excerpts. |
| `EDITION_KARAKEEP_URL` | Empty | Enables Karakeep export when paired with a key. |
| `EDITION_KARAKEEP_API_KEY` | Empty | Supplies the Karakeep credential through Infisical. |
| `EDITION_KARAKEEP_MODE` | `note` | Saves a living text bookmark. Use `list` to group it with up to 24 source and social link bookmarks per story. |
| `EDITION_EXPORT_WEBHOOK_URL` | Empty | Posts the JSON dossier to this absolute HTTP(S) URL. |
| `EDITION_EXPORT_WEBHOOK_SECRET` | Empty | Adds `X-Edition-Signature-256: sha256=<hex>` over the exact JSON body when set. |

Karakeep list mode reuses existing dossier bookmarks and saves the list and link
IDs in SQLite. Karakeep limits bookmark text to 100,000 UTF-16 code units.
Markdown and webhook exports retain the full dossier produced by Edition.

Webhook delivery blocks private addresses by default. `EDITION_ALLOW_PRIVATE_FEEDS=true`
also allows private webhook receivers. Webhook redirects return a delivery error.
The authenticated `GET /api/features` returns capabilities and exporter names.

## Syncing with upstream
```bash
git fetch upstream
git checkout main && git merge --ff-only upstream/main && git push origin main
git checkout homelab && git rebase main
```

## Homelab verification & readiness surfaces
- `ACCEPTANCE.md` + `web/tests/e2e/` — Playwright Chromium journeys (`npm --prefix web run test:e2e:smoke` on every push; full suite weekly in `.github/workflows/e2e-full.yml`).
- `.repo-ready.toml` — production ref, deploy, rollback, health, and smoke checks against `utility.ts`.
- `.homelab-secrets.yaml` — value-free Infisical credential manifest (validate with `secretctl consumer-manifest --file .homelab-secrets.yaml`).

## Deploying to `utility.ts`
```bash
ssh utility.ts 'cd /opt/stacks/edition && mkdir -p tracked-stories && before=$(git rev-parse HEAD) && git fetch origin --prune && git checkout homelab && git pull --ff-only origin homelab && ([ "$before" = "$(git rev-parse HEAD)" ] || printf "%s\n" "$before" > .git/edition-rollback-ref) && docker compose -p edition -f compose.yaml -f compose.homelab.yaml up -d --build'
```

## Rollback on `utility.ts`
`deploy_cmd` records the last pre-deploy commit SHA in `/opt/stacks/edition/.git/edition-rollback-ref` whenever `HEAD` moves. To roll back cleanly (without touching the `edition_edition_data` SQLite volume):
```bash
ssh utility.ts 'cd /opt/stacks/edition && target=$(tr -d "[:space:]" < .git/edition-rollback-ref) && git checkout homelab && git reset --hard "$target" && docker compose -p edition -f compose.yaml -f compose.homelab.yaml up -d --build'
```
Never run `docker compose down -v`. If a schema migration also needs reverting, stop `edition` first and restore the pre-deploy SQLite backup inside `/var/lib/docker/volumes/edition_edition_data/_data/` before starting the previous image.
