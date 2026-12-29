# Changelog

All notable user-facing changes to Edition are documented here. **Settings -> Releases** renders these release notes directly from this file, including offline.

## 2026-12-29: Clearer messages

### Fixed
- **Add feed:** When Edition can't read an address, it says so and asks you to check it. Before, it said "internal server error".
- **Search without a hit:** Edition says that nothing matches your search. Before, it said "You're all caught up".
- **Ended session:** The sign-in page says that your session has ended. Before, it showed the word "unauthorized".

## 2026-12-26: Read Edition in other apps

### Added
- **Offline reader API** allows connected reading apps to download feeds and articles in small pieces, catch up after a disconnect, and send read decisions without overwriting a newer mark as unread.
- **NetNewsWire sync** lets you read Edition subscriptions in a FreshRSS account and sync read marks and stars. Create a separate API token in Settings → Capture.
- **Lead photos on e-readers** let connected readers download black-and-white pictures with newspaper stories and topic posts. Readers can reuse photos they already have.
- **Ranked topics on e-readers** let connected devices download the same unread stories and individual posts you see when you open a front-page topic on the web.
- **Newspaper view** lets connected readers download the published front page, topic briefs, story overviews and source references together.

### Changed
- **Reading in other apps and Karakeep:** Reading one page from a Karakeep list in a connected app archives it in Karakeep, as in Edition. When the app sends several read pages at once, Edition can't tell reading from clearing a list, so it archives nothing.
- **Section sync** checks several sections together and downloads only the ranked pages that have changed since your last sync. Readers with enough memory can receive several large sections in one request.
- **Reading through a section** now keeps your place when you mark earlier articles read. The next page starts with the next story even as the unread list shrinks.
- **Newspaper stories** are grouped by topic, with publication names, source headlines and links to the original articles in each briefing.
- **Offline downloads** can deliver several articles in one compressed response. Readers can skip text already on the device while still checking for changed read marks and saved posts.

## 2026-12-25: Steadier background work

### Fixed
- **Short AI outages lose less:** When the AI service is down for a few minutes, Edition now keeps retrying its background work for about 17 minutes. Before, it gave up after about 15 seconds, so a few social posts were never matched to stories.

## 2026-12-24: Tracked stories in intaked

### Added
- **Send tracked stories to intaked automatically:** Turn it on in Settings, Capture. It is off until you do. Edition then sends each story in Tracked Stories and updates the same document when its sources or reactions change, at most every 6 hours. Anyone on your tailnet can read what is sent. Your notes and tags stay in Edition, and nothing is added to Saved. A story you remove from intaked is never sent automatically again.

## 2026-12-23: Pinned views and shared pages

### Added
- **Your Karakeep notes beside the page:** When you follow a Karakeep list as a feed, a page you open now shows the note, tags and highlights you made in Karakeep. They stay separate from your tags in Edition, and Edition changes nothing in Karakeep. Tags from Karakeep's AI are left out, and so are tags Edition adds to stories you track. The notes need a connection. Enable it with `EDITION_FEATURE_KARAKEEP_NOTES`.
- **Search and read intaked documents:** Open Saved and use **Search intaked** to run hybrid, keyword, or semantic searches across intaked sources without adding anything to All Unread. Pick a source to narrow results, open a hit to read its stored text inside Edition, and jump to the original or intaked page. Documents Edition sent to intaked itself are left out. Enable it with `EDITION_FEATURE_INTAKED` and `EDITION_INTAKED_URL`.
- **Remove a story from intaked:** Select Remove from intaked and confirm to delete a story document you previously sent to intaked, including documents sent before the update change if you still have the copy you sent.
- **Update a story in intaked:** Save a newer copy of a story you already sent to intaked and select Update in intaked to replace the old document in place, including documents sent before this change if you still have the copy you sent. Your notes and tags still stay in Edition.
- **Pin a view:** Open a topic, a feed or a tag, choose the filter and order, and select Pin this view. It waits under Pinned in the sidebar, for example unread stories tagged energy, newest first. A topic you pin stays active when Edition tidies its automatic topics. Enable it with `EDITION_FEATURE_PINNED_VIEWS`.
- **Why a story matched:** In a list filtered by tag, each story says whether your tag, the AI's tag or its topic put it there. That explains stories found through a narrower tag.
- **One line per story on phones:** List now shows a line about each story under its headline on phones too.
- **Read it here, archived in Karakeep:** When you follow a Karakeep list as a feed, a page you read in Edition is archived in Karakeep about a minute later. Mark all read archives nothing. Mark the page unread and it leaves the archive again, unless you archived it yourself. If Karakeep is down, Edition tries again later. Enable it with `EDITION_FEATURE_KARAKEEP_ARCHIVE_READ`.
- **Know when offline reading is not available:** If your browser is out of space or blocks storage, Edition now says that stories can't be kept for offline reading. Reading online works as before. The notice goes away when stories can be kept again.

### Changed
- **Remove a pin:** On a view you already pinned, the button now says Remove pin.
- **Pages you read stay read:** When a second feed brings a page you already read, it arrives as read. A page you only cleared with Mark all read still comes in as unread.
- **Clearer lines in List:** The line starts with the news instead of "Bottom line". A grouped story without a summary yet shows a source's own words, with the source's name.

### Fixed
- **Videos and social posts read properly:** A link to YouTube, Vimeo, X, Bluesky or Reddit now shows what it is: the video's name, maker and picture, or the words of the post. Before, YouTube showed its page footer, Vimeo showed a robot check and posts were empty. This also applies to links you save by address.
- **Real titles for shared links:** A shared link that arrived with its web address as the title now gets the page's own title when Edition can read it.
- **One page, one story:** The same page from two feeds is now always one story when the copies are up to 30 days apart. Before, Edition could miss some of them. This suits a Karakeep list you follow as a feed.
- **Private feed addresses stay private:** A feed address can hold a secret. Error messages and the text Edition sends to the AI now name only the site.
- **Counts when storage is full:** If your browser has no room for new stories, a background sync no longer puts old counts and stories back on the page.
- **My tags after a delete:** Deleting a tagged page you saved by URL now updates the counts under My tags at once.
- **Pin errors:** When a pin can't be saved or removed, the message now always names the one that failed.

## 2026-12-22: Find what you saved, List view and story copies

### Added
- **Send a story to intaked:** Save a story copy and select Send to intaked to find it there later by words from an article or a comment. Edition shows a link when it arrives, or says why it did not. Nothing is sent until you ask, and your notes and tags stay in Edition. Edition cannot take a document back from intaked. Enable it with `EDITION_FEATURE_INTAKED`.
- **Your own tags:** Select + Tag on any story to add a tag of your own. My tags in the sidebar opens every story that has it. Your tags also work in tag filters, follows, story copies and exports, the AI never changes them, and cleanup keeps the articles you tagged. Enable it with `EDITION_FEATURE_PERSONAL_TAGS`.
- **Find saved articles by what you remember:** Search in Saved now covers the source, the author and your own note as well as the text. The words can come from different places, so a source name plus one word from the article is enough.
- **Search comments in Saved:** Words from a comment find the saved article it was about. The result shows the comment that matched and links to it. This needs a connection.
- **Tags for story copies:** Choosing a tag in Saved now filters story copies as well as articles. An open copy shows its tags.
- **Story copies:** Open Capture on a story and select Save story copy to keep its sources and reactions as they are now. The copy stays the same when the live story changes, and cleanup never removes it. Save again after an update to get a new dated version. Enable it with `EDITION_FEATURE_STORY_COPIES`.
- **Search in story copies:** Search in Saved finds a copy by words from an article or from a reaction, and shows the passage that matched. Copies you have opened can be read offline.
- **Full text when you save:** Saving an article also fetches its page when the feed sent only part of it. Each saved article says what was kept: article text, feed text or a link only.
- **List view:** Switch any stream from Cards to List to scan one short row per story. Moving with J and K or scrolling marks nothing read. Select a headline or press Enter to open the story where it sits, and Escape to return to the same row. Enable it with `EDITION_FEATURE_LIST_VIEW`.
- **Choose what you save in List:** Saving a grouped story asks which source to keep, so you know which article you saved.

### Fixed
- **Missing AI headlines and tags:** When the AI wrote a headline that was too long, the story got no AI headline and no tags. Edition now asks for a shorter one. If that fails too, you see the publisher's headline and still get the tags. Stories that missed out are tried again.
- **Kept article text:** If fetching a saved page again fails, the text Edition already had stays visible. Before, it was hidden.
- **Saved stories:** A story you just saved now shows as saved when you open Saved. Before, its button offered to save it again.
- **Failed exports:** If a story is tracked but its export fails, Capture now says so and shows why.
- **Prompt edits:** A prompt is locked while it saves or resets, so text you type then is no longer lost.
- **Revoked tokens:** Revoking a new API token also removes its copy box.
- **Saved count:** Removing a grouped story with several saved articles now lowers the Saved count by the right number.

## 2026-12-21: Unread stories and homelab decision model

### Added
- **Weekly briefing:** Open Updates you follow on the Front Page to catch up on the past seven days. Stories are grouped by followed subject and link to their sources and discussion.

### Changed
- **AI decisions:** Homelab Edition now uses Qwen 3.8 27B for story and topic decisions.

### Fixed
- **AI decisions:** Qwen 3.8 27B now receives a schema that requires a score for every story or topic question. Retries request a fresh answer instead of reusing a cached incomplete reply.
- **Unread stories:** Marking stories read as you scroll no longer skips stories on the next page. Refresh to see new arrivals or restart an expired list with the same filters.

## 2026-12-20: AI headlines and topic tags

### Added
- **Tag review:** Standardize tags with aliases and broader subjects. Review new tags each week in Settings.
- **Follow topics and tags:** Follow a subject to see new unread matches in Updates you follow. Stories that match several follows appear once.
- **Social brief:** Ask Edition to summarize the most reposted social posts in a time window. Each takeaway links to the original posts.
- **Updates you follow:** The Front Page shows recent changes to tracked stories. Select one to jump to its new items in Connections.
- **Tracked Stories:** Find the stories you follow in the sidebar, including ones you’ve already read.
- **New story updates:** See new sources and discussion posts on tracked cards. Open Connections to see what’s new and mark those updates seen.
- **Connections in Capture:** Dossiers include links between the story’s source articles when Connections is enabled.
- **Connections drawer:** Open Connections on a story card to read the sources, see how they link to each other, and find earlier coverage and social discussion. Enable it with `EDITION_FEATURE_STORY_GRAPH`.
- **AI headlines and tags:** Turn on either feature to scan stories, filter by tag, and include generated details in exported dossiers. Adjust the instructions in Settings → Prompts.

### Fixed
- **New sources first:** Connections puts new sources at the top of tracked stories.
- **Sidebar loading:** Speed up unread counts for Social Links so large libraries open faster.

## 2026-12-19: Agent CLI, Hybrid Search, Retention Cleanup, OIDC, Pluggable AI, and Image Viewer

### Added
- **Durable story dossiers:** Capture can include full source text and links to previous coverage. Karakeep list mode groups the living dossier with source and social bookmarks, and a webhook can send the dossier as JSON.
- **Living story Capture dossiers:** Added a **Capture** tray on story cards with **Track live dossier** and **Copy Markdown**, exporting summary, followed social reactions, linked sources, and wider social reactions as an auto-updating Markdown dossier to your configured destinations.
- **Social Most shared sort filter:** Added a **Most shared** sort mode with `6h`, `24h`, and `7d` windows to **Social Links**, counting distinct non-muted followed sharers and displaying a share-count badge on cards.
- **Homelab LiteLLM bridge and overlay:** Added `ai-bridge/` and `compose.homelab.yaml` for LiteLLM translation and Infisical env delivery without modifying upstream `compose.yaml`.
- **Agent-forward HTTP CLI and hybrid archive search:** Added `GET /api/search` (`fts`, `semantic`, and Reciprocal Rank Fusion `hybrid` modes across all archive scopes including story clusters and saved bookmarks) and a full HTTP-backed `edition` CLI (`auth`, `health`, `save`, `saved`, `edition`, `stream`, `search`, `article`, `cluster`, `feedback`, `coverage`, `feeds`, `topics`, `prompts`, `schema`, `agent-guide`) with auto-JSON/NDJSON, compact summaries, `--fields` projection, stdin batching, `--dry-run` safety previews, and deterministic exit codes.
- **Automatic retention cleanup and `edition prune`:** Added opt-in retention limits (`EDITION_RETENTION_DAYS`, `EDITION_UNREAD_RETENTION_DAYS`, `EDITION_SOCIAL_RETENTION_DAYS`, `EDITION_RETENTION_VACUUM`), a daily background pruning job, and the `edition prune` CLI command (`--dry-run`, `--vacuum`, `--json`) that removes old unsaved articles and unreferenced social posts while keeping FTS5, embeddings, live vector search, story clusters, and client sync state consistent. Saved items and manual bookmarks are never deleted.
- **OpenID Connect sign-in:** Configure `EDITION_OIDC_ISSUER`, a client ID, and `EDITION_OIDC_ALLOWED_USERS` to sign in through an identity provider (such as Kanidm, Authentik, or Keycloak) using the authorization code flow with PKCE. Email username claims require a verified email (`email_verified=true`), first sign-in bootstraps the owner account, and `EDITION_OIDC_ONLY=true` disables password and passkey sign-in and hides those controls in **Settings -> Account**.
- **Independent AI providers per role:** Choose LunaRoute or Ollama (local or hosted) separately for embeddings, story and topic decisions, and briefing generation via `EDITION_EMBED_PROVIDER`, `EDITION_DECIDER_PROVIDER`, and `EDITION_LLM_PROVIDER` (see `docs/ai-providers.md`). Ollama embeddings are stored under an `ollama/` namespace so existing vectors stay intact, and `OLLAMA_API_KEY` is only sent to `https://` endpoints.
- **Fullscreen article image viewer:** Click or tap article images to expand them fullscreen with pinch, wheel, double-click, and keyboard zoom and drag-to-pan, while leaving tiny icons, broken images, and non-image hyperlinks untouched.
- **Local OPML import before account setup:** Run `edition import-opml` with a file path or standard input (`-`) to preload subscriptions and folders into the local SQLite database while keeping first-run account setup available to the owner.

### Changed
- **Optional Capture and Most shared controls:** Capture appears when story archives are enabled. Most shared appears in Social Links when enabled. Capture names the destinations you configured.
- **Front Page Top Stories heading and scannable prose:** Added a **Top Stories** heading above the Front Page blurb, improved `.edition-prose` list spacing and bold contrast, and enabled wrapping on desktop card action strips.
- **Docker Compose loopback default:** `compose.yaml` now binds Edition to `127.0.0.1:8080` by default. Set `EDITION_HOST_IP` to publish on another host interface and `EDITION_PORT` to choose a different host port.
- **Saved defaults to All:** Opening **Saved** now shows all saved articles by default (including articles saved while reading), while the **Unread** toggle still filters to unread saves.

### Fixed
- **Retention protects tracked stories:** Cleanup keeps tracked articles, tracked cluster members, and their attached social posts.
- **Private link sharing:** The PWA share target now submits via `POST /share` and the updated bookmarklet uses a URL fragment with `noreferrer,noopener`, keeping shared URLs and titles out of HTTP request URLs, `Referer` headers, and Cache Storage. Copy the updated bookmarklet from **Settings -> Capture**.
- **Feed discovery log privacy:** Failed feed discovery lookups now log a safe failure category without recording private subscription URLs, credentials, or upstream redirect details.
- **Recluster topic assignment:** `edition recluster` now runs topic assignment after topic discovery in both full and `--topics-only` modes so freshly discovered topics populate `article_topics` before ranking and edition generation.
- **Tablet card footer and header layout:** The mobile-only **Tune** button now stays hidden on tablet and desktop widths, and the desktop header wraps cleanly at tablet widths so **Mark all as read**, search, and feed actions stay visible without clipping.

## 2026-12-10: Social Links Mark-All-Read

### Fixed
- **Mark all as read on Social Links:** Clicking **Mark all as read** in the combined **Social Links** view now marks all qualifying social articles and social story clusters read cleanly (with Undo support) while leaving unrelated RSS feeds, Saved articles, muted authors, and unfollowed backlinks untouched.

## 2026-12-09: Native Feedback Integration, Social Link Feeds, and Unified Settings

### Added
- **One-step Feedback connection:** Paste any Feedback feed, OPML, or base URL with feed token under **Settings -> Social** to auto-discover X, Threads, and LinkedIn sources, toggle individual sources, keep per-source conditional polling watermarks, and preserve follow-graph and reply/mention semantics.
- **First-class per-platform social link feeds:** Outbound web links shared on X, Threads, LinkedIn, and Bluesky surface as dedicated feeds (`X Links`, `Threads Links`, `LinkedIn Links`, `Bluesky Links`) under the **Social Links** category in the sidebar, supporting unread counts, mark-all-as-read, and offline PWA sync.
- **JSON Feed social sources:** Connect standalone JSON Feed 1.1 social feeds under **Settings -> Social** with AES-GCM encrypted feed URL storage, redacted URL display, conditional `ETag`/`Last-Modified` polling, author follow toggles, repost/reply filters, and `LinkedIn` and `JSON Feed` labels in **Articles & social**.
- **Atom related link extraction and in-place entry updates:** Atom feeds now extract `<link rel="related">` URLs ahead of inline links and update existing articles in place when `<updated>` advances while preserving read and saved state.

### Changed
- **Unified Settings workspace:** Merged **Manage feeds** (`Feeds` and `Social`) into a single responsive **Settings** dialog (`Feeds`, `Social`, `Reading`, `Prompts`, `Capture`, `Account`, `Releases`) with one **Settings** button in the sidebar footer, a quick **+** add-feed shortcut beside **Feeds**, and a **Social settings** header button on social link feeds.

## 2026-12-07: v2026.12.07 - Articles & Social, Shared Links, and Social Clustering

### Added
- **Versioned releases and CLI version command:** Added CalVer `v2026.12.07` builds for Linux and macOS (`amd64` and `arm64`), an `edition version` (`--version` / `-v`) CLI command, a `version` field on `/api/health`, and a release version badge inside **Settings -> Releases**.
- **Bluesky (ATProto) following links and social context:** Connect your Bluesky handle and an App Password under **Manage Feeds -> Social** (supporting both `bsky.social` and custom PDS hosts) to pull outbound links shared by people you follow, deduplicate them against RSS and Saved articles, boost multi-sharer stories in ranking, configure **Social scope**, and browse shared links in a dedicated **Social Links** view.
- **Unified collapsible Articles & social drawer beneath stories:** Stories show one collapsible **Articles & social** drawer (inspired by Nerdticker) directly below the action bar, combining member articles and social posts on one editorial timeline with followed and post counts, provenance verbs (`linked it`, `quoted it`, `discussing it`), an **Also passed along by** corroboration line for bare link shares, **Show all posts** expansion, reversible inline account muting with **Undo**, and a single **Collapse articles & social** option under **Settings -> Reading**.
- **Linkless social reaction clustering:** Substantive linkless Bluesky posts from people you follow are embedded and matched to related stories and topics using a customizable `social_story_match` prompt under **Settings -> Prompts**, appearing in the **Social** section with a `discussing it` label.
- **Provider-agnostic social ingestion API:** Added `POST /api/social/ingest` and provider-agnostic social tables so Mastodon, X, Threads, and other collectors can plug into the same **Articles & social** drawer and **Social Links** pipeline later.

## 2026-12-05: Release notes, Dark mode, and Passkey sign-in

### Added
- **Release notes in Settings:** Read Edition's changelog directly inside **Settings -> Releases**, bundled into the app so it works offline too.
- **Dark mode and Match-device mode:** Added a WCAG AA+ editorial dark palette, smoked Liquid Glass mobile chrome, zero-flash pre-paint boot, dynamic `<meta name="theme-color">` updates, and a **Theme** selector (`Match device`, `Light`, `Dark`) under **Settings -> Appearance**.

### Changed
- **Public site refresh:** Updated the Edition marketing site templates, bundled Inter typography, and refreshed live product captures.

### Fixed
- **Passkey sign-in on signed-out visits:** `GET /api/auth/status`, `/api/auth/logout`, and `/api/auth/logout-all` now report enrolled passkeys while signed out so **Sign in with Passkey** appears immediately on the login screen.

## 2026-12-01: First-run onboarding, Passkeys, Device Codes, and Tailscale HTTPS

### Added
- **First-run account onboarding:** Authentication is enabled by default (`EDITION_AUTH_DISABLED=true` opts out locally). New installs lock protected routes until an owner creates a username and password in the web UI, with persistent SQLite session signing secrets and `edition reset-password` CLI recovery.
- **WebAuthn passkeys:** Enroll Face ID, Touch ID, or password-manager passkeys right after any non-passkey login, sign in with one tap over HTTPS, and manage passkeys, passwords, or **Sign out everywhere** under **Settings -> Account**.
- **RFC 8628 device-code auth for API clients:** CLI tools and scripts can request a short code via `POST /api/auth/device/start`, send you to `/device?code=...` for browser approval, and receive a revocable Bearer API token without pasting passwords.
- **Per-IP rate limiting and privilege separation:** Added sliding-window rate limits on login, passkey, and device-code routes, and restricted account, token, and passkey management to browser sessions (`403` for Bearer tokens).
- **Tailscale HTTPS serving:** Added `EDITION_PUBLIC_URL` support so Edition runs cleanly behind `tailscale serve --https=443` with Secure Context WebAuthn origins and `Secure` session cookies.

### Changed
- **Offline cache hygiene:** Bumped the Service Worker API cache to `v3`, excluded `/api/settings/` and `/device` navigations from caching, and made logout unconditionally clear IndexedDB, Cache Storage, and in-flight syncs even when offline.

## 2026-11-30: Read-It-Later Queue, API Tokens, and Non-Destructive Unsubscribe

### Added
- **Read-It-Later capture queue:** Save any web URL directly into Edition from the inline **Save URL** bar, Quick Switcher, Apple Shortcuts, PWA Share Target, browser bookmarklet, or `POST /api/saved`, with full Readability HTML extraction, personal notes, refetch, and an unread-first **Saved** view.
- **Personal API tokens:** Create, copy once, and revoke `ed_...` Bearer tokens under **Settings -> Capture** alongside ready-to-copy iOS Shortcut and bookmarklet snippets.

### Changed
- **Instant non-destructive unsubscribe:** Unsubscribing soft-marks a feed (`unsubscribed_at`) instead of deleting historical posts, keeps old saved and read stories intact, excludes unsubscribed feeds from future Front Page editions, and shows clear confirmation loading states.

## 2026-11-29: Pure-Go SQLite Migration, Front Page Editions, and iPhone Duo Polish

### Added
- **Front Page dated editions:** Replaced the horizontal topic bar with a dated Front Page briefing summarizing each topic cluster, paired with on-demand **Previous Coverage** timelines showing related earlier stories.
- **Editable AI prompts:** View, customize, and reset story overview, Front Page edition, and topic clustering prompts under **Settings -> Prompts**.
- **Mobile Liquid Glass and iPhone Duo cover-screen UX:** Added a beveled right/left cover-screen gutter dock, 44px touch targets, swipe-to-save and swipe-to-read trays, scroll auto-mark-read, compact 3-story density, and **Settings -> Reading** controls (including desktop/tablet compact view and configurable collapsed sources).
- **Automatic infinite scroll and full-stream Mark all as read:** Streams load the next page automatically as you scroll, and **Mark all as read** lets you clear either visible items or the entire feed/topic.

### Changed
- **Pure-Go SQLite single-container architecture:** Migrated Edition off PostgreSQL 17 and `pgvector` to a single pure-Go SQLite (`modernc.org/sqlite`, `CGO_ENABLED=0`) container with WAL mode, FTS5 search, an in-memory int8 vector index with float32 rerank, and a `cmd/pg2sqlite` migration tool.
- **Topic streams default to Unread:** Opening a topic cluster now defaults to unread stories instead of showing all stories.

## 2026-11-28: Custom Prompt Topics, Offline-First PWA, and Mobile Redesign

### Added
- **Custom prompt-driven topic clusters:** Define your own topics with a name and natural-language prompt, and preview matching stories before saving.
- **Local-first offline PWA:** Added incremental `/api/sync` delta syncing, an IndexedDB local corpus and query engine, a background Web Worker sync coordinator, offline mutation queueing, and installable PWA icons and manifest.
- **iPhone Duo Safari and mobile/iPadOS layout:** Added safe-area support, hinge-aware two-pane fold/unfold behavior, native swipe action trays, and a condensed two-pane category workspace for **Manage Feeds** with URL editing and OPML import/export.
- **Project documentation and media:** Added MIT license, README, screenshots, and a 1080p promotional video.

### Changed
- **Story-first editorial reading:** Unified visual design with Newsreader and Inter typography, story-first cluster overviews, flush expandable sub-articles with readable text by default, preview thumbnails, keyboard navigation (`j`/`k`, arrows, `?`, `Cmd/Ctrl+K`), and desaturated styling for read stories.

## 2026-11-27: Initial Edition Architecture

### Added
- **Design and core architecture:** Specified Edition as a single-user editorial feed reader combining RSS/Atom ingestion, FreshRSS archive import, LunaRoute embeddings and decision models, automatic story clustering, topic ranking with per-story/per-topic thumbs-up and dimming feedback, and keyboard-first reading.
