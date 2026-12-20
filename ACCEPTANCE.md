# Acceptance journeys

Each journey names who acts, where they start, the steps in order, and what they
see at the end. Every journey maps to one Playwright spec under `web/tests/e2e/`.

Journeys tagged `@smoke` are read-only and finish in under two minutes in
Chromium at `1280x800` and `390x844`.

## J1 — Read the Front Page Top Stories @smoke

- **Who:** A reader opening Edition.
- **Start:** The reader opens `/` with a seeded dated Front Page edition and one
  active topic brief (`Technology`).
- **Steps:** Read the Front Page digest, then select **Open topic** on the
  **Technology** card.
- **What they see:** The Front Page shows the **Top Stories** heading above the
  bulleted digest, and selecting **Open topic** opens the **Technology** stream
  showing the seeded clustered story headline.

## J2 — Scan a story card without action-bar clipping @smoke

- **Who:** A reader triaging unread stories on desktop or mobile.
- **Start:** The reader opens `/` and switches to **All Unread** with a seeded
  multi-source story cluster that has attached social commentary.
- **Steps:** Inspect the cluster card's action bar, then expand **Articles &
  social**.
- **What they see:** The page has no horizontal overflow, every visible button
  in the card action bar stays inside the viewport without clipping, and
  expanding **Articles & social** reveals both the linked source articles and
  the attached social post.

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

## J5 — Follow a story through Connections

- **Who:** A reader deciding what to read next about a story.
- **Start:** Open All Unread with the Connections feature enabled.
- **Steps:** Open Connections on the grid battery story and then close it.
- **What they see:** The drawer starts closed. Once open, it shows the source
  articles, a link from one source to another, the attached social post, and
  earlier coverage. Closing the drawer hides the context again.
