# Homelab Edition Fork (`kombiz/edition`)

## Branch layout
- `main` — clean mirror of `upstream/main` (`obra/edition`). Never commit custom changes here.
- `homelab` — personal branch deployed on `utility.ts:/opt/stacks/edition`.

## Customizations on `homelab`
1. **Front Page readability:** `Top Stories` heading above the blurb, crisper `.edition-prose` list/strong styling, and wrapping safety on desktop action bars.
2. **Social `Most shared` filter:** Native `6h` / `24h` / `7d` most-shared sort on the Social stream.
3. **Living Story Archive:** Capture tracks stories and refreshes their dossiers in local Markdown and Karakeep. The dossier includes sources, social voices, and previous coverage when available. Retention keeps tracked articles, all articles in tracked clusters, and their attached posts.
4. **Homelab wiring (`ai-bridge/`, `compose.homelab.yaml`):** LiteLLM bridge sidecar + Infisical `/etc/edition/edition.env` (`EDITION_LITELLM_API_KEY`, `EDITION_KARAKEEP_API_KEY` and `EDITION_INTAKED_AUTH_TOKEN`).

## Optional features and export destinations

On a stock install, the features below are off. The homelab overlay opts in to
**Most shared**, AI headlines and tags, Markdown under `/data/tracked-stories`,
full source text, and Karakeep list mode. The bridge gets its LiteLLM key from
`/etc/edition/edition.env`. Edition sends the `bridge-managed` placeholder to
the local bridge.

| Environment variable | Default | What it controls |
| --- | --- | --- |
| `EDITION_FEATURE_LIST_VIEW` | `false` | Adds a List and Cards switch to story streams. The choice is saved in each browser. The homelab overlay enables it. |
| `EDITION_FEATURE_STORY_COPIES` | `false` | Saving a feed article also fetches its page in the background and shows what text was kept. Adds **Save story copy** to Capture. Copies are listed and searched in Saved, and cleanup never removes them. Needs Capture. The homelab overlay enables it. |
| `EDITION_FEATURE_SOCIAL_MOST_SHARED` | `false` | Shows Most shared in Social Links. |
| `EDITION_FEATURE_STORY_ARCHIVE` | `false` | Enables Capture and tracking without an export destination. A configured exporter also enables Capture. |
| `EDITION_FEATURE_AI_HEADLINES` | `false` | Shows generated headlines on story cards and dossiers when available. |
| `EDITION_FEATURE_STORY_GRAPH` | `false` | Puts source articles, social posts, and previous coverage in one collapsed Connections drawer. Capture preserves links between sources in Markdown, Karakeep notes, and webhook JSON. The homelab overlay enables it. |
| `EDITION_FEATURE_TAG_TAXONOMY` | `false` | Applies tag aliases and broader subjects to search filters and follows, and adds a weekly review in Settings. Requires AI tags. |
| `EDITION_FEATURE_WEEKLY_BRIEFING` | `false` | Adds an on-demand, seven-day briefing to Updates you follow. Requires subject follows. |
| `EDITION_FEATURE_SUBJECT_FOLLOWS` | `false` | Adds follows for topics and AI tags in Updates you follow. Requires followed updates and uses the existing SQLite database. |
| `EDITION_FEATURE_FOLLOWED_UPDATES` | `false` | Shows recent tracked story updates on the Front Page. Requires Tracked Stories. The homelab overlay enables it. |
| `EDITION_FEATURE_SOCIAL_BRIEF` | `false` | Enables an on-demand AI brief of the most reposted posts in Social Links. Requires a configured text model. The homelab overlay enables it. |
| `EDITION_FEATURE_TRACKED_UPDATES` | `false` | Adds Tracked Stories and marks new sources and discussion posts in Connections. Requires Connections and a configured archive. The homelab overlay enables it. |
| `EDITION_FEATURE_PERSONAL_TAGS` | `false` | Lets you add your own tags to stories and lists them in the sidebar. They work in tag filters, follows, story copies and exports. Cleanup keeps articles you tagged. Requires AI tags. The homelab overlay enables it. |
| `EDITION_FEATURE_PINNED_VIEWS` | `false` | Adds **Pin this view** to topics, feeds and tags, and lists pins in the sidebar. Lists filtered by tag say why each story matched, and List shows one line per story on phones. Pinned topics are never retired. No AI calls. Views with a tag need AI tags. The homelab overlay enables it. |
| `EDITION_FEATURE_AI_TAGS` | `false` | Adds topic chips to cards and merges AI tags with topics in dossier exports. Click a chip to filter the stream. |
| `EDITION_ARCHIVE_DIR` | Empty | Writes Markdown dossiers to this path. |
| `EDITION_ARCHIVE_FULL_TEXT` | `false` | Includes up to 100,000 runes of cleaned text per source in each dossier. The default uses excerpts. |
| `EDITION_FEATURE_INTAKED` | `false` | Adds **Search intaked** in Saved (needs `EDITION_INTAKED_URL`, no key required) and **Send to intaked** on story copies (also needs story copies and the key). Turning it off disables both. The homelab overlay enables it. |
| `EDITION_INTAKED_URL` | Empty | The address of intaked. |
| `EDITION_INTAKED_AUTH_TOKEN` | Empty | Supplies intaked's sending key through Infisical. |
| `EDITION_KARAKEEP_URL` | Empty | Enables Karakeep export when paired with a key. |
| `EDITION_KARAKEEP_API_KEY` | Empty | Supplies the Karakeep credential through Infisical. |
| `EDITION_KARAKEEP_MODE` | `note` | Saves a living text bookmark. Use `list` to group it with up to 24 source and social link bookmarks per story. |
| `EDITION_FEATURE_KARAKEEP_ARCHIVE_READ` | `false` | Archives a page in Karakeep after you read it in Edition. Works for pages from a Karakeep list you follow as a feed at `EDITION_KARAKEEP_URL`. Requires the Karakeep address and key. The homelab overlay enables it. |
| `EDITION_FEATURE_KARAKEEP_NOTES` | `false` | Shows your Karakeep note, tags and highlights on the same page in Edition. Works for pages from a Karakeep list you follow as a feed at `EDITION_KARAKEEP_URL`, and for copies of them in other feeds. Requires the Karakeep address and key. The homelab overlay enables it. |
| `EDITION_EXPORT_WEBHOOK_URL` | Empty | Posts the JSON dossier to this absolute HTTP(S) URL. |
| `EDITION_EXPORT_WEBHOOK_SECRET` | Empty | Adds `X-Edition-Signature-256: sha256=<hex>` over the exact JSON body when set. |

**Archive in Karakeep after reading** runs once a minute in the background, so reading
never waits for it. If Karakeep fails, Edition tries again on the next run. **Mark all
read** archives nothing. Marking a page unread takes it out of the archive only if
Edition put it there. Karakeep has no read mark, so the archive is the closest match.

**Notes from Karakeep** are read when you open a page (`GET /api/karakeep/articles/{id}`,
Karakeep 0.35.0). Edition looks up the bookmark by its ID, so archived pages work too. It
changes nothing in Karakeep, stores nothing, keeps nothing for offline reading and adds
nothing to exports. If Karakeep fails, the page still opens and says the notes could not
be loaded. Karakeep's AI tags are left out. Edition tags the pages of stories you track,
and Karakeep records those tags as yours. On those pages (tagged `edition-story`) Edition
hides every tag in its own style, such as `grid-storage`, even if you added it yourself.

Karakeep list mode reuses existing dossier bookmarks and saves the list and link
IDs in SQLite. Karakeep limits bookmark text to 100,000 UTF-16 code units.
Markdown and webhook exports retain the full dossier produced by Edition.

**Send to intaked** on a story copy sends it each time you ask: the headline,
Edition's summary, the kept text, the reactions and the source links. It never
sends notes or tags. Anyone on the tailnet can read the document in intaked, which
needs no login. Saving a newer copy of a story already in intaked offers
**Update in intaked**, which replaces the existing document in place (including
documents sent before this change if you still have the copy you sent). Select
**Remove from intaked** to delete the story's document from intaked; deleting a
copy in Edition alone leaves the document in intaked until you remove it. Intaked's keyword search reads
the first 250,000 characters, and Edition says so when a story is longer.

**Send stories you track to intaked** is a switch in **Settings → Capture**, off by
default and stored in the database. When it is on, Edition checks every 5 minutes and
sends each row of `tracked_stories` as it is now, under the same document as copies
you sent by hand. It saves no story copy. It sends again only when sources or
reactions changed, at most once every 6 hours per story. A failed send waits an hour.
Untracking stops updates and leaves the document in intaked. **Remove from intaked**
stops automatic sends of that story for good, even if intaked fails to remove it;
you can still send it by hand. Removals made before this switch existed were not
recorded. To remove a story that was only sent automatically, save a copy of it first.
A source from a Karakeep list shows its site, not the name of your list.

**Search intaked** queries intaked on demand from Saved (`GET /api/intaked/sources`,
`GET /api/intaked/search`, `GET /api/intaked/documents/{id}`) without copying
documents into Edition's SQLite article stream or `All Unread`. It leaves out
documents with `source: "edition"` and any document ID Edition recorded in
`story_copy_sends` or `story_intaked_documents`.

Webhook delivery blocks private addresses by default. `EDITION_ALLOW_PRIVATE_FEEDS=true`
also allows private webhook receivers. Webhook redirects return a delivery error.
The authenticated `GET /api/features` returns capabilities and exporter names.

Enrichment uses Edition's configured text-generation model. Workers queue new
clusters and hydrated standalone articles. When both flags are off or text
generation is unconfigured, workers skip enrichment. Edit an enabled prompt
in **Settings → Prompts**. To apply the current prompts to an existing item,
send an authenticated `POST /api/stories/{kind}/{id}/enrich` with `cluster` or
`article` as the kind. A `202` means the job is queued. Repeating the request
reuses stored results when the model, prompts, and source text match.
The stream API accepts an exact tag slug in `?tag=grid-storage` when tags are on.

## Syncing with upstream

Keep `main` a fast-forward mirror of `upstream/main`. In a clean checkout you own:

```sh
git fetch upstream &&
  git switch main &&
  git merge --ff-only upstream/main &&
  git push origin main
```

Bring upstream changes into `homelab` through a reviewed sync PR so the deployed
branch keeps its history.

## Deploying to `utility.ts`

Follow the [Edition release runbook](docs/releasing.md) for pre-deploy checks,
screenshots, CI, and live verification. The executable commands live in
[.repo-ready.toml](.repo-ready.toml). Playwright fixtures and journeys live in
[ACCEPTANCE.md](ACCEPTANCE.md). `deploy_cmd` makes a checked database backup first
and deploys nothing if that fails. See the [credential manifest](.homelab-secrets.yaml)
for the names of the managed secrets.

## Full browser suite

CI runs only the `@smoke` journeys on a PR. Every journey runs once a week, on
Monday at 06:00 Central. A T3 scheduled task pushes `homelab` to the branch
`e2e-full/weekly`, which starts [e2e-full.yml](.github/workflows/e2e-full.yml).
GitHub's own schedule cannot do this: it reads the default branch, and that is
the upstream mirror. To run the suite now, use the commands in
[docs/releasing.md](docs/releasing.md#2-keep-ci-small).

## Rollback on `utility.ts`

When the production checkout advances, `deploy_cmd` records its prior commit
in `/opt/stacks/edition/.git/edition-rollback-ref`. Run `rollback_cmd` from
[.repo-ready.toml](.repo-ready.toml) to redeploy that commit. The command keeps
the `edition_edition_data` volume. Verify the restored ref and run the health
and smoke commands again.

The production SQLite file is in `edition_edition_data` at
`/var/lib/docker/volumes/edition_edition_data/_data/`. Preserve the volume
during recovery. `docker compose down -v` deletes that volume, so use the
release contract to recreate the containers.

The rollback command restores code and the image, never the database. Restore
the database too when the old code cannot use the new schema. Do it before
`rollback_cmd` if you can. Everything read,
saved or fetched after the backup is lost, so the steps keep the replaced files.
Run this on `utility.ts` with the file name that the deploy or `backup_cmd` printed. It stops
at the first error:

```sh
sudo sh -eus /opt/backups/edition/edition-TIME.db <<'EOF'
test -s "$1"
cd /opt/stacks/edition
data=/var/lib/docker/volumes/edition_edition_data/_data
old=$data/replaced-$(date -u +%Y%m%dT%H%M%SZ)
docker compose -p edition -f compose.yaml -f compose.homelab.yaml stop edition
mkdir "$old"
for file in edition.db edition.db-wal edition.db-shm; do
  if [ -e "$data/$file" ]; then mv "$data/$file" "$old/"; fi
done
install -o 1000 -g 1000 -m 600 "$1" "$data/edition.db"
EOF
```

Edition is stopped now. Start it on the old code in one of two ways:

- `rollback_cmd` has not run yet: run it now. It also starts Edition.
- `rollback_cmd` already ran: it refuses a second time. In `/opt/stacks/edition`,
  run `docker compose -p edition -f compose.yaml -f compose.homelab.yaml up -d`.

Then run the ref, health and smoke commands. Compare the row counts with the
backup output.
