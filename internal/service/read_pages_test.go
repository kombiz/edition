package service_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/feeds"
	"github.com/obra/edition/internal/service"
)

// A page the reader read must not come back as unread through a second feed,
// such as a list of pages shared from a phone. A page nobody read must arrive
// as unread, however it was marked read.
func TestReadPagesStayReadInAnotherFeed(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	mutations := service.NewMutationService(d, nil)
	other := seedFeed(t, d, "Other")
	page := func(name string) string { return "https://news.example/" + name }
	add := func(feedID int64, name string) int64 {
		t.Helper()
		var id int64
		if err := d.WriteQueryRow(ctx, `
			INSERT INTO articles (feed_id, guid, url, canonical_url, title, published_at, fetched_at)
			VALUES (?, hex(randomblob(8)), ?, ?, ?, ?, ?) RETURNING id`,
			feedID, page(name), page(name), name, db.Now(), db.Now()).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := d.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	check(mutations.SetArticleRead(ctx, add(other, "read"), true))
	group := add(other, "group")
	var story int64
	check(d.WriteQueryRow(ctx, `INSERT INTO story_clusters (headline, first_published_at, last_published_at) VALUES ('Group', ?, ?) RETURNING id`, db.Now(), db.Now()).Scan(&story))
	exec(`INSERT INTO story_cluster_articles (cluster_id, article_id) VALUES (?, ?), (?, ?)`, story, group, story, add(other, "group-two"))
	_, err := mutations.SetClusterRead(ctx, story, true)
	check(err)
	var saved int64
	check(d.QueryRow(ctx, `SELECT id FROM feeds WHERE kind = 'manual'`).Scan(&saved))
	check(mutations.SetArticleRead(ctx, add(saved, "saved"), true))
	undone := add(other, "undone")
	check(mutations.SetArticleRead(ctx, undone, true))
	check(mutations.SetArticleRead(ctx, undone, false))

	// Set back to unread in a list, then cleared with everything else.
	relisted := add(other, "relisted")
	check(mutations.SetArticleRead(ctx, relisted, true))
	_, err = mutations.SetArticlesReadBulk(ctx, []int64{relisted}, false)
	check(err)
	_, err = mutations.SetArticlesReadBulk(ctx, []int64{relisted}, true)
	check(err)

	// Unsubscribing clears the one story this feed has left.
	gone := seedFeed(t, d, "Gone")
	add(gone, "unsubscribed")
	check(service.NewFeedService(d, nil, nil, nil).DeleteFeed(ctx, gone))
	// So does clearing a feed with one story, and something later touches it.
	quiet := seedFeed(t, d, "Quiet")
	cleared := add(quiet, "cleared")
	_, err = mutations.MarkStreamReadAll(ctx, "feed", quiet)
	check(err)
	exec(`UPDATE articles SET state_updated_at = ? WHERE id = ?`, db.Now(), cleared)
	// Imports and first-time bookmarks are stored as read.
	exec(`UPDATE articles SET is_read = 1, read_at = NULL WHERE id = ?`, add(other, "imported"))
	add(other, "unread")

	names := []string{"read", "group", "saved", "undone", "relisted", "unsubscribed", "cleared", "imported", "unread", "new"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>Shares</title>`)
		for _, name := range names {
			fmt.Fprintf(w, `<item><guid isPermaLink="false">%s</guid><title>%s</title><link>%s?utm_source=phone</link></item>`, name, name, page(name))
		}
		fmt.Fprint(w, `</channel></rss>`)
	}))
	defer srv.Close()
	var shares int64
	check(d.WriteQueryRow(ctx, `INSERT INTO feeds (url, title) VALUES (?, 'Shares') RETURNING id`, srv.URL).Scan(&shares))
	poller := feeds.NewPoller(d, srv.Client(), nil, 1)
	read := func() map[string]bool {
		t.Helper()
		check(poller.PollFeedNow(ctx, shares))
		rows, err := d.Query(ctx, `SELECT guid, is_read, read_at IS NOT NULL FROM articles WHERE feed_id = ?`, shares)
		check(err)
		defer rows.Close()
		got := map[string]bool{}
		for rows.Next() {
			var name string
			var isRead, hasTime bool
			check(rows.Scan(&name, &isRead, &hasTime))
			if isRead != hasTime {
				t.Errorf("%s: read = %t but has a read time = %t", name, isRead, hasTime)
			}
			got[name] = isRead
		}
		check(rows.Err())
		if len(got) != len(names) {
			t.Errorf("got %d articles, want %d", len(got), len(names))
		}
		return got
	}

	wantRead := map[string]bool{"read": true, "group": true, "saved": true}
	for name, got := range read() {
		if got != wantRead[name] {
			t.Errorf("%s: read = %t, want %t", name, got, wantRead[name])
		}
	}
	// Set back to unread, it stays unread on the next poll.
	exec(`UPDATE articles SET is_read = 0, read_at = NULL WHERE feed_id = ? AND guid = 'read'`, shares)
	if read()["read"] {
		t.Error("another poll marked a page read again")
	}
}

// A feed address can hold a secret. Subscribing again without a title must not
// put it in the feed's name, which reaches the model with the old articles.
func TestSubscribingAgainKeepsTheFeedName(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	const address = "https://keep.example/rss?token=hush"
	codec := feeds.NewOPMLService(d)
	svc := service.NewFeedService(d, nil, nil, codec)
	feed, err := svc.CreateFeed(ctx, address, "Shares", nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, again := range map[string]func(title string) error{
		"add feed": func(title string) error { _, err := svc.CreateFeed(ctx, address, title, nil); return err },
		"import": func(title string) error {
			_, err := codec.ImportOPML(ctx, strings.NewReader(`<opml version="2.0"><body><outline text="`+title+`" xmlUrl="`+address+`"/></body></opml>`))
			return err
		},
	} {
		for _, step := range [][2]string{{"", "Shares"}, {"Renamed", "Renamed"}, {"Shares", "Shares"}} {
			if err := svc.DeleteFeed(ctx, feed.ID); err != nil {
				t.Fatal(err)
			}
			if err := again(step[0]); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			var title string
			if err := d.QueryRow(ctx, `SELECT title FROM feeds WHERE id = ? AND unsubscribed_at IS NULL`, feed.ID).Scan(&title); err != nil || title != step[1] {
				t.Errorf("%s with title %q: name = %q, %v; want %q", name, step[0], title, err, step[1])
			}
		}
	}
}
