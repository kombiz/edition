# Offline reader API

Use these endpoints when a device has a bounded local cache. All routes use Edition’s normal API authentication. Send the device’s bearer token over a protected connection. Keep the token off removable media. Successful responses are UTF-8 JSON, normally at most 65,536 bytes including the final newline. Only the section batch route supports a larger reply by request. Send JSON request bodies no larger than 65,536 bytes.

## Scan the library

Start with `GET /api/offline/sync`. Continue with `GET /api/offline/sync?cursor=<next_cursor>`. Treat cursor and version strings as opaque. The example uses abbreviated values.

```json
{
  "library_id": "lib",
  "generation": "gen",
  "next_cursor": "checkpoint",
  "has_more": false,
  "changes": [
    {
      "kind": "feed",
      "id": 44,
      "feed": {
        "title": "Local news",
        "feed_kind": "rss",
        "category": "Daily",
        "subscribed": true,
        "unread_count": 3
      }
    },
    {
      "kind": "article",
      "id": 120,
      "article": {
        "title": "The coast",
        "feed_id": 44,
        "subscribed": true,
        "published_at": "2026-12-23T09:00:00.000000000Z",
        "is_read": false,
        "read_revision": 2,
        "is_saved": true,
        "saved_at": "2026-12-23T10:00:00.000000000Z",
        "content_version": "version",
        "body_bytes": 16,
        "cluster_id": 11,
        "headline": "A coastal storm"
      }
    }
  ]
}
```

Each page has at most 128 changes. Key each record by `(kind, id)`. Merge by ID, even when a source arrives before its feed. A cluster spans one or more articles, possibly on different pages. An ungrouped article omits `cluster_id` and `headline`. Missing `saved_at` means no save timestamp is available. Titles, headlines and category names are limited to 192 characters. Unread totals count articles in that feed. A false `subscribed` identifies a manual container or an unsubscribed feed. Keep saved items even if the subscription ends.

Persist each page and its cursor together. Continue until `has_more` is false and store that final cursor as the start of the next incremental scan. The server fixes an upper sequence for each pass. An edit that moves a pending item beyond the upper sequence arrives in the next pass. A page can be empty. Never infer deletion from absence. The server keeps one index entry per live feed and article, so intermediate edits can be coalesced.

## Fetch a body

Request `GET /api/offline/articles/120?version=<content_version>&offset=0`. The optional offset is a UTF-8 **byte** position. Use the returned offset verbatim. Text comes from the extraction when available and otherwise from feed text.

```json
{"library_id":"lib","generation":"gen","article_id":120,"content_version":"version","text":"A quiet morning.","next_offset":16,"has_more":false}
```

Each chunk contains at most 10,240 bytes of text and ends on a character boundary. An empty body is valid. A `409` means the version changed. Discard unfinished chunks, revalidate the article, and restart its body at zero. A `404` means the article is unavailable. Revalidate before removing anything.

## Reconcile cached articles

On reconnect verify the library identity and generation first. Revalidate every cached and pending article, including items outside the most recent pages. Send `POST /api/offline/revalidate` with 1 to 16 distinct positive IDs.

```json
{"library_id":"lib","generation":"gen","article_ids":[120,122]}
```

The response has `library_id`, `generation` and `results` in request order. Each present entry has the same shape as an article change with the extra field `"status":"present"`. An explicitly missing item looks like this.

```json
{"kind":"article","id":122,"status":"missing"}
```

To fetch missing text in the same round trip, include `known_versions` with one string per ID, in order. Use the cached content version for an existing copy and an empty string for a missing copy. For changed or missing copies, `article.text` can contain the complete source, including an empty string. A missing field means no text was sent. Fetch changed text separately with the resumable endpoint if needed. The server packs whole bodies up to 10 KiB each inside the same 64 KiB JSON limit, allowing for escaped characters. A subscription or saved flag is required to include a body.

For offline routes, request `Accept-Encoding: deflate` to allow zlib compression. Check `Content-Encoding` before decoding and enforce the limit on decoded bytes.

Keep the reader's pending decisions separate from the latest server state. A successful revalidation can retire a missing article or a read already reflected on the server. A timeout or failed request cannot.

## Newspaper

`GET /api/offline/paper` returns the latest published date, a lead summary, topic briefs and recent story overviews in reading order. Stories with a shared topic are consecutive. A cluster appears once under the published topic that covers the most member articles. Total assignment confidence and then editorial order resolve ties. A story with no matching topic has no `topic` field. The candidate window is the 32 latest clusters with overviews. Within that window, selection takes the newest story from each topic before the second story from any topic. Articles from social and manual feeds use the original site name or domain when available.

The `sources` array contains article IDs. For stories the parallel `credits` array contains each member’s `outlet` and `title`. A Markdown destination that matches a member URL becomes `article:<id>` so a reader can open it locally. Only resolve IDs in this story’s source list. The response is limited to 64 KiB. It skips whole sections that do not fit and reserves room for stories. It never requests a generation or changes read status.

## Ranked topics

Briefs include the current `topic_id` when available, `unread_count` (zero if absent) and `is_dimmed` (false if absent). The brief’s `count` describes its editorial inputs. Use the topic ID to open its stream. Names can change.

Use `POST /api/offline/topics` to refresh the first ranked page of up to 16 distinct sections. Send their positive topic IDs in paper order. The optional `known_versions` array needs one string per ID. Use an empty string when there is no usable local copy.

```json
{"library_id":"lib","generation":"gen","topic_ids":[12,19],"known_versions":["previous-version",""]}
```

```json
{"library_id":"lib","generation":"gen","results":[{"topic_id":12,"version":"previous-version"},{"topic_id":19,"version":"new-version","page":{"library_id":"lib","generation":"gen","topic_id":19,"sections":[]}}]}
```

Results are an ordered, nonempty prefix. If more sections remain, send the unreturned suffix in the next request. The decoded reply fits 64 KiB by default. To combine several large changes, set `max_bytes` between 65,536 and 262,144 inclusive. An omitted or zero value selects the default. Each individual page still fits 64 KiB. The first page reserves room for the batch envelope and always has the same boundary regardless of its position in the request. A version covers the complete rendered page including source credits, images and the continuation cursor. Treat it as opaque. Store the page and version together after verifying both identities. Omitted `page` means reuse the matching local page. An empty `sections` array means replace the previous list. A library or generation mismatch returns `409`. Use the individual route for continuations.

`GET /api/offline/topics/{id}` uses the same ranked unread query as the web topic view. A cluster can appear under multiple topics. The `sections` array contains `story` entries with Markdown and ordered source credits, including clusters without written overviews. An `article` entry carries a snippet and a single source ID. Fetch the article body through the ordinary revalidation and text endpoints. Opening a topic leaves read state alone.

Follow `next_cursor` with `?cursor=...` while present. Keep this value opaque. The cursor identifies the first unseen item so reading earlier articles does not skip the start of the next page. If the item has left the stream, or the saved cursor has only an offset, Edition uses that offset against the current ranking. Each response holds up to one web page within the 64 KiB envelope. An individual item too large to fit alone gets a shortened overview and up to 32 credits. Results reflect current ranking at request time. Bind cached pages to the authenticated library, generation and topic ID. Treat a partial download separately from a complete stream.

## Download lead images

Newspaper stories and ranked topic entries can include an optional image reference. Its article ID belongs to that entry’s `sources`. Stories use the first eligible picture in the web stream’s member order, restricted to the sources included in the response. Listing a page never contacts publishers.

```json
{"image":{"article_id":120,"version":"f4f73eaf9228e898bb3cc827fb27eec0"}}
```

Cache images by version within the current library and generation. An image version consists of 32 lowercase hexadecimal characters derived from the selected URL and rendering settings. Two articles with the same picture can share a cached copy. A publisher replacing the file at the same URL will not invalidate that copy.

For a cache miss, send `GET /api/offline/images/120?version=f4f73eaf9228e898bb3cc827fb27eec0` during sync. Edition looks up the source again, checks the version, and fetches the publisher image over HTTP or HTTPS. It downsizes the picture to fit 576 × 288 pixels, keeping its proportions and avoiding enlargement. It composites transparency onto white and dithers grayscale to black and white.

```json
{"width":11,"height":2,"bits":"oKABQA==","version":"f4f73eaf9228e898bb3cc827fb27eec0"}
```

Verify the version and decode `bits` using standard padded base64. Rows run from top to bottom. Each row starts on a byte boundary and occupies `ceil(width / 8)` bytes. Within each byte, the high bit is the leftmost pixel and 1 means black. Unused bits at the right edge are zero. The decoded length must equal the row size times `height`, at most 20,736 bytes.

Pictures are optional. Keep the text available if a picture fails. A `404` means no usable picture was available, a `409` means the reference changed, and a `503` means both conversion slots were busy. Edition allows five seconds to fetch up to 4 MiB of JPEG, PNG, WebP or GIF data. It accepts up to 8,388,608 pixels and at most 8,192 pixels per edge. Private network destinations remain blocked even when private feeds are enabled.

## Submit explicit reads

Send `POST /api/offline/read` with 1 to 16 distinct articles. Record the original revision when the reader decides to mark the individual source read. Preserve that revision across revalidation, power loss and retries.

```json
{"library_id":"lib","generation":"gen","reads":[{"article_id":120,"read_revision":2}]}
```

The response uses the same `results` envelope as revalidation. The server checks all observations in a single write transaction. Each result includes the current article except when missing.

| Status | Meaning |
| --- | --- |
| `applied` | The observed revision matched. The server marked this source read. |
| `already_read` | The source was read already. Its read timestamp is unchanged. |
| `conflict` | A different decision left this source unread. Preserve that choice. A fresh explicit read can use the returned revision. |
| `missing` | The article has been deleted. Retire this pending action. |

Only retry unconfirmed actions. A read applied before a lost reply can come back as `already_read` or as `conflict` after another client marks the source unread. An explicit mark as unread increments the revision even when the source was already unread. Saving, changing text and opening an article do not count as read decisions.

## Identity and recovery

Reject responses from a different library or generation. On `401` or `403`, stop replaying and require authentication. On `409` from a scan or batch, start a fresh scan without a cursor and check identity again. Isolate pending work for the original library if either value differs. On `400` correct the request. Keep unconfirmed actions across network and server errors.

**Restoring a database snapshot requires an operator step.** A restored database contains the original library identity and generation. With Edition stopped, run the following once against the restored, migrated SQLite database before clients reconnect. A fresh installation already has its own identity.

```sql
UPDATE offline_library SET generation = lower(hex(randomblob(16))) WHERE id = 1;
```

Check that one row changed. Existing cursors, body versions and conditional reads now belong to the previous generation. Keep the new generation stable during normal restarts.
