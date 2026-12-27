# Acceptance journeys

Each journey names who acts, where they start, the steps in order, and what they
see at the end. Every journey maps to one Playwright spec under `web/tests/e2e/`.

Journeys tagged `@smoke` are read-only and finish in under two minutes in
Chromium at `1280x800` and `390x844`. CI runs them on every PR to `homelab`.

The other journeys run in the full suite: weekly, and when a branch named
`e2e-full/<name>` is pushed. [docs/releasing.md](docs/releasing.md#2-keep-ci-small)
has the commands.

## J1 — Read the Front Page Top Stories @smoke

- **Who:** A reader opening Edition.
- **Start:** The reader opens `/` with a seeded dated Front Page edition and one
  active topic brief (`Technology`).
- **Steps:** Read the Front Page digest, then select **Open topic** on the
  **Technology** card.
- **What they see:** The Front Page shows the **Top Stories** heading above the
  bulleted digest, and selecting **Open topic** opens the **Technology** stream
  showing the seeded clustered story headline.

### Updates you follow in J1

With the feature enabled, the Front Page shows the tracked fixture's source and
discussion counts in **Updates you follow**. Select the story to open its
Connections drawer directly. The new source is first and retains its **New**
label until the reader marks the updates seen.

Open **Weekly briefing** in the same section. The reader sees the last seven
days of stories grouped by followed subject, including stories already read.
A story that matches both a topic and a tag appears once, with links to its
source and available discussion.

## J2 — Scan a story card without action-bar clipping @smoke

- **Who:** A reader triaging unread stories on desktop or mobile.
- **Start:** The reader opens `/` and switches to **All Unread** with a seeded
  multi-source story cluster that has attached social commentary.
- **Steps:** Inspect the cluster card's action bar, then open and close
  **Connections**.
- **What they see:** The page has no horizontal overflow, every visible button
  in the card action bar stays inside the viewport without clipping.
  **Connections** starts closed. It shows source articles, a link between
  sources, the attached social post, and earlier coverage when opened.
  Closing it hides that context.

## J3 — Capture a story dossier and copy Markdown

- **Who:** A reader archiving a developing story and its social reactions.
- **Start:** The reader opens **All Unread** against a seeded local fixture
  instance.
- **Steps:** Select **Capture** on the seeded story cluster, select **Track live
  dossier (Markdown)**, reload the page, reopen **Capture**, and
  select **Copy Markdown**.
- **What they see:** The card button switches to **Captured** and remains
  tracked after reload, and selecting **Copy Markdown** confirms the Markdown
  export was copied or downloaded.

## J4 — Find more stories with an AI tag @smoke

- **Who:** A reader scanning the unread stream.
- **Start:** The reader opens **All Unread** in the local fixture with AI
  headlines and tags enabled.
- **Steps:** Read the AI headline, select its **grid-storage** tag, then clear
  the active filter.
- **What they see:** The tagged article stays in the stream, the untagged
  cluster disappears, and clearing the filter restores the cluster.

## Tracked Stories in J2

Find the untracked county story in **All Unread**, then open **Tracked Stories**
from the sidebar. The county story is absent. The tracked regional pilot story
appears even though it was read. Open **Connections** on that story, even if
another story is also tracked. It shows the new source and social post with **New**
labels, and a **Mark updates seen** control. The new source is listed before
older sources. The marker stays until acknowledged.

## J5 — Keep reading across a page boundary

- **Who** A reader who marks stories read by scrolling.
- **Start** Open the local fixture's **Paging reports** feed with 55 unread stories.
- **Steps** Select **Unread** and scroll past a few stories. After Edition records a read,
  scroll to the end of the first 50 stories.
- **What they see** Story 51 follows story 50. All 55 titles appear once, in order.

If the reading session expires, the reader can select **Refresh** at the bottom
of the list. Edition opens the first page of the same feed and filter.

## J6 — Scan a feed in List without losing your place @smoke

- **Who** A reader with many stories to get through.
- **Start** Open the local fixture's **Paging reports** feed, with List enabled on
  the server and Cards selected.
- **Steps** Scroll partway down, select **List**, then select **Cards**. On a phone,
  both choices are in **Stream options**.
- **What they see** The same story stays in view after each switch, at the same
  height. If its top was hidden, it returns just below the header. Reloading the
  page keeps the chosen layout. The card size preference does not change.

Then skim the feed in **List** with J and K, and by scrolling. Each story is one
short row with its source, headline, summary, age and bookmark. New activity on a
tracked story shows as a count. The selection stays put until its row leaves the
screen. Nothing is marked read, and no article is fetched, until the reader asks.

Select a headline, or press Enter, to open that story in place with its sources,
discussion, tracking and read control. Opening another story closes the first.
Select the headline or **Close story**, or press Escape, to return to the same
row at the same height. Opening a story does not mark it read.

Press S on a grouped story. Edition opens it and asks which source to save.
Choose one with J and K or its star, and only that source is saved. The row then
shows that the story has a saved source.

Go offline and reload. List is still selected, stories open from the offline
library, and scrolling still marks nothing read.

With `EDITION_FEATURE_LIST_VIEW` off, there is no switch and streams show Cards.

## J7 — Keep a story for later

- **Who** A reader who wants to find an article again.
- **Start** Open a story that Edition has only as a feed excerpt, with
  `EDITION_FEATURE_STORY_COPIES` enabled on the server.
- **Steps** Select **Save**.
- **What they see** The article is saved at once. A label says what Edition kept:
  **Article text kept**, **Feed text kept** or **Link only**. Edition then fetches
  the article's own page in the background. If the page has more text than the
  feed, the label changes to **Article text kept** after the next refresh. If the
  page cannot be fetched, the feed text stays, with the reason and a way to retry.

Then open **Capture** on a story and select **Save story copy**. Edition says how
many sources and reactions it kept, and which sources lack the full article. Find
the copy in **Saved**. Each copy shows its date, its
sources, what text each source had, and the reactions at that time. Search in
Saved for words from an article or a reaction. The copy appears with the passage
that matched. **Check for changes** makes a new version only when the live story
has new material. Deleting a copy asks first. A copy stays after cleanup removes
the live story, and a copy opened before can be read offline.

## J8 — Find something you saved

- **Who** A reader who remembers something about a saved article, but not its headline.
- **Start** Open **Saved**.
- **Steps** Search for the source, the author or a word from your note. Add words
  from the article to narrow it down.
- **What they see** The saved articles that contain every word. The words can come
  from different places: `harbor electric` finds an article from Harbor Ledger
  about electric ferries. Story copies can be found by their source names too.

Then search for words from a comment you remember. The saved article appears with
the comment that matched and a link to it. Words the article lacks must all be in
the same comment. Comments need a connection: offline, Saved searches the
articles, their sources, authors and notes.

With AI tags on, choose a tag on a saved article or in an open story copy. Saved
then shows only the articles and copies with that tag. Clear the tag to see
everything again.

## J9 — Tag a story yourself

- **Who** A reader who wants their own way to group stories.
- **Start** Open any story, with AI tags and `EDITION_FEATURE_PERSONAL_TAGS`
  enabled on the server.
- **Steps** Select **+ Tag**, type a name and press Enter. Edition suggests names
  you already use. Then choose the tag under **My tags** in the sidebar.
- **What they see** Your tags come first and look different from the AI's. **My
  tags** opens every story with that tag, read or not, including pages you saved
  by URL. A tag on a grouped story stays with its articles when the story regroups.
  Tag filters, follows, story copies and exports include your tags. Cleanup keeps
  articles you tagged. Remove a tag from the same place. A tag with no stories leaves
  the list. Deleting a tagged page you saved by URL updates the counts at once.

## J10 — Send a story copy to intaked

- **Who** A reader who wants to find a story outside Edition.
- **Start** Save a story copy, with `EDITION_FEATURE_INTAKED`, an intaked address
  and a key set on the server.
- **Steps** Select **Send to intaked**, right after saving or on a copy in **Saved**.
  Save a newer copy of the same story and select **Update in intaked**. Then select
  **Remove from intaked** and confirm.
- **What they see** **Sent to intaked** with a link to the document. If it did not
  arrive, Edition says why and offers **Try again**. On a newer copy of a story that
  already arrived, Edition shows **An older copy is in intaked** with a link to the
  existing document and offers **Update in intaked**, which replaces that document in
  place (including documents sent before this change if you still have the copy you
  sent). An older copy shows **A newer copy is in intaked** with the link and does
  not overwrite or remove it. If updating fails, the existing link stays visible and
  Edition offers **Try again**. **Remove from intaked** asks before deleting the
  document in intaked; if removal fails, the link stays visible, and once intaked
  confirms removal Edition shows **Removed from intaked** and offers **Send to
  intaked** again. The copy remembers the result. Nothing is sent until the reader
  asks, or turns on **Send stories you track to intaked** in **Settings**, **Capture**.
  That switch starts off and says that anyone on the tailnet can read what is sent.
  With it on, tracked stories are sent and updated without adding copies to **Saved**,
  and a story the reader removed from intaked is not sent automatically again. Notes and tags never leave Edition. A very long story says that intaked's
  keyword search can miss the end.

## J11 — Pin a view and come back to it

- **Who** A reader who checks one subject often, such as unread stories about energy.
- **Start** Open a topic or a feed, or choose a tag, with
  `EDITION_FEATURE_PINNED_VIEWS` enabled on the server.
- **Steps** Choose the filter and the order, then select **Pin this view**. Later,
  open it under **Pinned** in the sidebar.
- **What they see** The same subject, filter and order, with new stories that match.
  In a list filtered by tag, each story says whether your tag, the AI's tag or its
  topic put it there. In List, each story has one line about it on a phone too. The
  line is Edition's summary, or a source's own words with its name. A story whose
  feed sent only a link has no line. On a pinned
  view the button says **Remove pin**. A pinned
  topic stays active when Edition tidies its automatic topics. If a pin cannot be
  saved or removed, the message names the one that failed. Pins need a
  connection, and a search is not part of a pin. Topic and feed pins work with
  AI tags off.

## J12 — Read what you shared from your phone

- **Who** A reader who shares pages to Karakeep from a phone or a browser.
- **Start** Turn on RSS for a Karakeep list and copy its address.
- **Steps** Select **Add feed**, paste the address, select **Find feeds** and
  subscribe. Then open **Unread**.
- **What they see** Each shared page once. A page they already read in Edition stays
  read and does not come back to Unread. A page cleared by **Mark all read** was not
  read, so it does come back. A page that another feed also carries is one story, up
  to 30 days apart. If the feed fails, the message names the site and never shows the
  address, because the address holds a secret.
  With `EDITION_FEATURE_KARAKEEP_ARCHIVE_READ` on, a page they read in Edition is
  archived in Karakeep within about a minute. **Mark all read** archives nothing.
  Marking the page unread takes it out of the archive, unless they archived it
  themselves. If Karakeep is down, reading works as before and Edition tries again.
- **Videos and social posts** A shared YouTube or Vimeo video shows its name, its maker
  and a picture that opens the video. A shared X, Bluesky or Reddit post shows what the
  site publishes about it, such as the words of the post. Karakeep's feed carries only a
  title, a link and a date, so Edition asks the site itself. A link that arrived without
  a title gets one. If the video or post is gone, the story keeps its title and link and
  never shows the site's footer or a robot check. `internal/feeds/embed_test.go` covers
  this without calling the sites.

## J13 — Know when stories cannot be kept offline @smoke

- **Who** A reader whose browser has no room, or does not let Edition store anything.
- **Start** Open Edition in that browser.
- **Steps** Read as usual. Later, make room and select **Sync offline library**.
- **What they see** One short notice says that stories can't be kept for offline
  reading and that changes made offline may be lost. Reading online works as before.
  The notice does not repeat, and the reader can dismiss it. The sidebar says **Not
  kept offline** when there is no earlier offline library. When a sync can keep the
  stories again, the notice goes away. In normal use there is no notice.

## Social brief in J4

Open **Social Links**, select a time window, and choose **Summarize shared posts**.
Edition shows an AI summary of the posts with the highest reported repost counts
in that window. Each takeaway links to the original posts. The existing smoke
journey uses a seeded social post and a local fixture for the AI provider.

## Following subjects in J1

With a topic and tag already followed in the fixture, check the follow controls
from their stream and filtered view. The Front Page shows new unread stories that match either one, including stories
you have not tracked. If a story matches both, it appears once with both
subjects. Open the matching story from Updates you follow.

## Tag standards in J4

Open **Settings**, then **Tag review**. See whether review is due, recent tags
awaiting review, and the saved AI safety rules. Filtering for a broader tag
includes stories tagged with its narrower subject. A story carrying a saved
alias displays the standard tag.

## J14 — Search and read intaked documents @smoke

- **Who:** A reader looking up a document stored in intaked from Edition.
- **Start:** Open **Saved** against the seeded fixture with intaked enabled.
- **Steps:** Check the **Intaked source** menu, search for a topic across all
  sources, filter to one source, and open a matching document inline.
- **What they see:** Non-Edition sources with counts (never `edition`), matching
  documents with Edition's own sent copies excluded, the full stored text and
  summary inside Edition with a link to open the document in intaked, zero
  horizontal overflow on desktop and mobile, and no change to **All Unread**.

## J15 — See your Karakeep notes beside a page @smoke

- **Who** A reader who writes notes, adds tags or marks text in Karakeep.
- **Start** Follow a Karakeep list as a feed, with `EDITION_FEATURE_KARAKEEP_NOTES` on.
- **Steps** Open a page from that list, or the same page from another feed.
- **What they see** **From Karakeep** above the text, with their note, their tags and
  their highlights in the order of the page. It is read-only and separate from their
  tags in Edition. Karakeep's AI tags are left out. So are the tags Edition adds to
  pages of tracked stories, even when the reader added the same tag. A page they
  archived in Karakeep still shows its notes. A page without notes shows nothing extra.
  If Karakeep fails, the page opens as usual and one line says the notes could not be
  loaded. The notes are not kept for offline reading and never appear in exports.
