# Reading Edition in NetNewsWire

1. Open Edition over HTTPS. Under **Settings → Capture**, make a dedicated API token for NetNewsWire. Treat the token as a password with access to your Edition library.
2. In NetNewsWire open **Settings → Add Account → FreshRSS**.
3. Enter `edition` for the username and paste that token into the password field. Use your Edition server’s full API URL, for example `https://edition.example.org/api/greader.php`.
4. Add the account and refresh. Subscriptions and category folders come from Edition. Open a post to mark it read, or star it to save it in Edition. Refresh to send pending changes and pick up edits from other devices.

Manage feeds and folders in Edition. This is the Google Reader subset used by NetNewsWire for reading and state sync. Subscription management, OPML upload, folder edits and custom tags are outside its scope. A separate API token per client lets you revoke access in Edition without disrupting other devices. Revocation cannot erase content already downloaded.

## What syncs

- Each feed and post has its Edition database ID. Story clusters appear as individual posts. Active subscriptions exclude social sources, standalone bookmarks and unsubscribed feeds.
- The starred ID list includes all of Edition’s Saved items. NetNewsWire may omit posts without a matching subscription. Changes from this API apply only to current subscriptions. Unstarring a standalone bookmark never deletes it.
- Reader edits apply when the server receives them. A disconnected client can overwrite another device’s edit on reconnect. For a bounded cache with conflict detection, use the [offline reader API](offline-reader.md) for library identity, revalidation, article text and conditional reads. A Reader ID page is a list, not a change cursor or a snapshot.

## Wire reference

The API base is `/api/greader.php`. Use HTTPS. Keep all credentials out of URLs and logs.

- `POST /accounts/ClientLogin` accepts form fields `Email` (a nonempty client label) and `Passwd` (an Edition API token). Take the `Auth` value from the text reply and send it as `Authorization: GoogleLogin auth=<value>`. It contains the token in a reversible encoding and has the same sensitivity. The browser password and session cookie do not grant Reader access.
- Every other endpoint below is relative to `/reader/api/0/`. Clients can also use `Authorization: Bearer <Edition API token>` directly. Each request checks the current token. The two POST endpoints require form encoding and `T` from `GET token` using the same authorization header. Fetch a fresh `T` on a token rejection.
- `GET subscription/list?output=json` returns `subscriptions[]` with `id` (`feed/42`), `title`, `url`, `htmlUrl` and `categories[]` containing `id` and `label`. `GET tag/list` includes the starred tag and populated category folders.
- `GET stream/items/ids?output=json&s=user/-/state/com.google/reading-list&n=128` returns `itemRefs[].id` as decimal strings, newest ingested ID first. Pass `xt=user/-/state/com.google/read` for unread items. Select `s=user/-/state/com.google/starred` or `s=feed/42` for a different stream. `ot` restricts by fetch time in inclusive Unix seconds. The page size `n` ranges from 1 to 1000 and defaults to 1000. Repeat the same query with `c=<continuation>` until `continuation` is absent. Start from the first page to see newer arrivals.
- `POST stream/items/contents` takes up to 150 repeated `i` fields. Use the full item tag with 16 hexadecimal digits, e.g. `tag:google.com,2005:reader/item/000000000000002a` for decimal 42. Each entry in `items[]` includes its ID, `origin.streamId`, HTML in `summary.content`, article link, dates and state tags. Pruned items are omitted. Subscription lists and full content batches can exceed the offline API’s byte budget.
- `POST edit-tag` takes up to 1000 such `i` fields and one `a` (add) or `r` (remove) field set to `user/-/state/com.google/read` or `user/-/state/com.google/starred`. An accepted edit returns `OK`. Removed and out-of-scope posts are skipped.

## Interoperability check

Tested the unmodified [NetNewsWire 7.4.1 sources](https://github.com/Ranchero-Software/NetNewsWire/tree/9db0a80830379f41adb49738136c942c76d5c98b) using the iOS app, build 7257, in a new iOS simulator against Edition’s real HTTP router and disposable SQLite data on loopback. The account loaded a folder, a subscription, article bodies and initial read and star states. Opening and starring an article, refreshing and checking Edition confirmed both writes. Marking another unread and removing its star also reached Edition. A server-side reversal plus a new article appeared on the next refresh.

Run `go test ./internal/api -run '^TestReader'` for repeatable checks of authentication, pagination across concurrent changes, state sync, bookmark preservation and a native offline read racing a Reader unread.
