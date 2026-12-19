# Homelab Edition Fork (`kombiz/edition`)

## Branch layout
- `main` — clean mirror of `upstream/main` (`obra/edition`). Never commit custom changes here.
- `homelab` — personal branch deployed on `utility.ts:/opt/stacks/edition`.

## Customizations on `homelab`
1. **Front Page readability:** `Top Stories` heading above the blurb, crisper `.edition-prose` list/strong styling, and wrapping safety on desktop action bars.
2. **Social `Most shared` filter:** Native `6h` / `24h` / `7d` most-shared sort on the Social stream.
3. **Living Story Archive (`900_tracked_stories.sql`):** `Capture` tray (`Track` + `Copy Markdown`) syncing living dossiers (Summary → Followed voices → Sources → Wider voices) to local Markdown (synced to Obsidian) and Karakeep.
4. **Homelab wiring (`ai-bridge/`, `compose.homelab.yaml`):** LiteLLM bridge sidecar + Infisical `/etc/edition/edition.env` (`EDITION_LITELLM_API_KEY` and `EDITION_KARAKEEP_API_KEY`).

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
