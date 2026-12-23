package feeds

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/obra/edition/internal/db"
)

// repeatsFeed serves whatever items hold, like a list of shared pages.
type repeatsFeed struct {
	id    int64
	items [][3]string // guid, title, link
}

func (f *repeatsFeed) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/rss+xml")
	fmt.Fprint(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>Shares</title>`)
	for _, item := range f.items {
		fmt.Fprintf(w, `<item><guid isPermaLink="false">%s</guid><title>%s</title><link>%s</link></item>`, item[0], item[1], item[2])
	}
	fmt.Fprint(w, `</channel></rss>`)
}

func newRepeatsFeed(t *testing.T, d *db.DB) (*repeatsFeed, func()) {
	t.Helper()
	feed := &repeatsFeed{}
	srv := httptest.NewServer(feed)
	t.Cleanup(srv.Close)
	feed.id = repeatsInsert(t, d, `INSERT INTO feeds (url, title) VALUES (?, 'Shares') RETURNING id`, srv.URL+"/rss?token=hush")
	poller := NewPoller(d, srv.Client(), nil, 1)
	return feed, func() {
		t.Helper()
		if err := poller.PollFeedNow(context.Background(), feed.id); err != nil {
			t.Fatalf("PollFeedNow: %v", err)
		}
	}
}

func repeatsInsert(t *testing.T, d *db.DB, query string, args ...any) int64 {
	t.Helper()
	var id int64
	if err := d.WriteQueryRow(context.Background(), query, args...).Scan(&id); err != nil {
		t.Fatalf("insert: %v", err)
	}
	return id
}

func repeatsExec(t *testing.T, d *db.DB, query string, args ...any) {
	t.Helper()
	if _, err := d.Exec(context.Background(), query, args...); err != nil {
		t.Fatalf("exec: %v", err)
	}
}

// repeatsArticle stores a page in another feed.
func repeatsArticle(t *testing.T, d *db.DB, feedID int64, page string) int64 {
	t.Helper()
	return repeatsInsert(t, d, `
		INSERT INTO articles (feed_id, guid, url, canonical_url, title, published_at, fetched_at)
		VALUES (?, ? || hex(randomblob(8)), ?, ?, 'Known page', ?, ?) RETURNING id`,
		feedID, page, page, CanonicalizeURL(page), db.Now(), db.Now())
}

// repeatsRead marks articles read in one action, as the reader or a bulk clear does.
func repeatsRead(t *testing.T, d *db.DB, ids ...int64) {
	t.Helper()
	now := db.Now()
	repeatsExec(t, d, `UPDATE articles SET is_read = 1, read_at = ?, state_updated_at = ?
		WHERE id IN (SELECT value FROM json_each(?))`, now, now, db.JSONInt64s(ids))
}

func repeatsState(t *testing.T, d *db.DB, feedID int64) map[string]bool {
	t.Helper()
	rows, err := d.Query(context.Background(),
		`SELECT guid, is_read, read_at IS NOT NULL FROM articles WHERE feed_id = ?`, feedID)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer rows.Close()
	state := map[string]bool{}
	for rows.Next() {
		var guid string
		var read, hasReadAt bool
		if err := rows.Scan(&guid, &read, &hasReadAt); err != nil {
			t.Fatalf("scan: %v", err)
		}
		if read != hasReadAt {
			t.Errorf("%s: is_read = %t but read_at set = %t", guid, read, hasReadAt)
		}
		state[guid] = read
	}
	return state
}

func TestPollerKeepsReadPagesRead(t *testing.T) {
	d := db.NewTestDB(t)
	other := repeatsInsert(t, d, `INSERT INTO feeds (url, title) VALUES ('https://other.example/rss', 'Other') RETURNING id`)
	var saved int64
	if err := d.QueryRow(context.Background(), `SELECT id FROM feeds WHERE kind = 'manual'`).Scan(&saved); err != nil {
		t.Fatalf("find the Saved feed: %v", err)
	}

	repeatsRead(t, d, repeatsArticle(t, d, other, "https://news.example/read"))
	repeatsRead(t, d, repeatsArticle(t, d, saved, "https://news.example/saved-read"))
	repeatsArticle(t, d, other, "https://news.example/unread")

	// One story read as a group: every member is marked in the same action.
	groupA := repeatsArticle(t, d, other, "https://news.example/group")
	groupB := repeatsArticle(t, d, other, "https://elsewhere.example/group")
	cluster := repeatsInsert(t, d, `INSERT INTO story_clusters (headline, first_published_at, last_published_at, article_count) VALUES ('Group', ?, ?, 2) RETURNING id`, db.Now(), db.Now())
	repeatsExec(t, d, `INSERT INTO story_cluster_articles (cluster_id, article_id) VALUES (?, ?), (?, ?)`, cluster, groupA, cluster, groupB)
	repeatsRead(t, d, groupA, groupB)

	// "Mark all read" clears unrelated stories together. That is not reading.
	repeatsRead(t, d,
		repeatsArticle(t, d, other, "https://news.example/cleared"),
		repeatsArticle(t, d, other, "https://news.example/cleared-too"))

	// A page with nothing after the host is not one story.
	repeatsRead(t, d, repeatsArticle(t, d, other, "https://news.example/"))

	feed, poll := newRepeatsFeed(t, d)
	feed.items = [][3]string{
		{"read", "Read", "https://news.example/read?utm_source=phone#top"},
		{"saved-read", "Saved", "https://news.example/saved-read"},
		{"group", "Group", "https://news.example/group"},
		{"unread", "Unread", "https://news.example/unread"},
		{"cleared", "Cleared", "https://news.example/cleared"},
		{"home", "Home", "https://news.example/"},
		{"new", "New", "https://news.example/new"},
	}
	poll()
	want := map[string]bool{
		"read": true, "saved-read": true, "group": true,
		"unread": false, "cleared": false, "home": false, "new": false,
	}
	got := repeatsState(t, d, feed.id)
	if len(got) != len(want) {
		t.Fatalf("articles = %v, want %d", got, len(want))
	}
	for guid, read := range want {
		if got[guid] != read {
			t.Errorf("%s: read = %t, want %t", guid, got[guid], read)
		}
	}

	// Another poll adds nothing, and a page set back to unread stays unread.
	repeatsExec(t, d, `UPDATE articles SET is_read = 0, read_at = NULL WHERE feed_id = ? AND guid = 'read'`, feed.id)
	poll()
	got = repeatsState(t, d, feed.id)
	if len(got) != len(want) || got["read"] {
		t.Errorf("after a second poll: %v, want the same articles with read still unread", got)
	}
}

// Some feeds point every entry at one page, such as a changelog. Reading that
// page elsewhere must not hide their later entries.
func TestPollerKeepsNewEntriesOfOnePageFeedUnread(t *testing.T) {
	d := db.NewTestDB(t)
	other := repeatsInsert(t, d, `INSERT INTO feeds (url, title) VALUES ('https://other.example/rss', 'Other') RETURNING id`)
	feed, poll := newRepeatsFeed(t, d)
	feed.items = [][3]string{{"v1", "Version 1", "https://tool.example/changelog"}}
	poll()
	repeatsRead(t, d, repeatsArticle(t, d, other, "https://tool.example/changelog"))
	feed.items = append(feed.items, [3]string{"v2", "Version 2", "https://tool.example/changelog"})
	poll()
	if got := repeatsState(t, d, feed.id); len(got) != 2 || got["v2"] {
		t.Errorf("articles = %v, want two with v2 unread", got)
	}
}

func TestPollerHidesFeedAddressInErrors(t *testing.T) {
	d := db.NewTestDB(t)
	drop := func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			conn.Close()
		}
	}
	dead := httptest.NewServer(http.HandlerFunc(drop))
	defer dead.Close()
	redirect := httptest.NewServer(http.RedirectHandler(dead.URL+"/moved/hush?token=hush", http.StatusFound))
	defer redirect.Close()
	host := func(raw string) string {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return u.Hostname()
	}

	for name, address := range map[string]string{
		"dropped connection": dead.URL + "/hush?token=hush",
		"redirect":           redirect.URL + "/hush?token=hush",
		"login in address":   strings.Replace(dead.URL, "http://", "http://hush:hush@", 1) + "/",
		"malformed":          dead.URL + "/hush?token=hush\x7f",
	} {
		id := repeatsInsert(t, d, `INSERT INTO feeds (url, title) VALUES (?, 'Private') RETURNING id`, address)
		if err := NewPoller(d, dead.Client(), nil, 1).PollFeedNow(context.Background(), id); err != nil {
			t.Fatalf("%s: PollFeedNow: %v", name, err)
		}
		got := pollerTestLoadFeed(t, d, id).lastError
		if got == "" || strings.Contains(got, "hush") {
			t.Errorf("%s: last_error = %q, want a reason without the address", name, got)
		}
		if name != "malformed" && !strings.Contains(got, host(dead.URL)) {
			t.Errorf("%s: last_error = %q, want the site name", name, got)
		}
	}
}
