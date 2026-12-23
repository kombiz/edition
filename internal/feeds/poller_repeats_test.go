package feeds

import (
	"context"
	"errors"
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

// Some feeds point every entry at one page, such as a changelog. Reading one of
// them must not hide another, on either side. A home page is not a story either.
func TestPollerKeepsEntriesOfASharedAddressUnread(t *testing.T) {
	d := db.NewTestDB(t)
	other := repeatsInsert(t, d, `INSERT INTO feeds (url, title) VALUES ('https://other.example/rss', 'Other') RETURNING id`)
	feed, poll := newRepeatsFeed(t, d)
	read := func(id int64) {
		repeatsExec(t, d, `UPDATE articles SET is_read = 1, read_at = ?, read_story = 1 WHERE id = ?`, db.Now(), id)
	}

	feed.items = [][3]string{{"v1", "Version 1", "https://tool.example/changelog"}}
	poll()
	read(repeatsArticle(t, d, other, "https://tool.example/changelog"))
	read(repeatsArticle(t, d, other, "https://app.example/changelog"))
	repeatsArticle(t, d, other, "https://app.example/changelog")
	read(repeatsArticle(t, d, other, "https://notes.example/changelog"))
	read(repeatsArticle(t, d, other, "https://news.example/"))
	read(repeatsArticle(t, d, other, "https://news.example/story"))
	feed.items = append(feed.items,
		[3]string{"v2", "Version 2", "https://tool.example/changelog"},
		[3]string{"app", "App version 2", "https://app.example/changelog"},
		[3]string{"notes2", "Notes 2", "https://notes.example/changelog"},
		[3]string{"notes1", "Notes 1", "https://notes.example/changelog"},
		[3]string{"home", "Home", "https://news.example/"},
		[3]string{"story", "Story", "https://news.example/story"})
	poll()
	got := repeatsState(t, d, feed.id)
	if len(got) != 7 || got["v1"] || got["v2"] || got["app"] || got["notes1"] || got["notes2"] || got["home"] || !got["story"] {
		t.Errorf("read = %v, want seven articles with only story read", got)
	}
}

// A feed that names neither itself nor its links must not lend them its address.
func TestPollerNeverStoresThePrivateAddressAsContent(t *testing.T) {
	d := db.NewTestDB(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<?xml version="1.0"?><rss version="2.0"><channel><item><guid isPermaLink="false">note</guid><description>A note</description></item></channel></rss>`)
	}))
	defer srv.Close()
	address := strings.Replace(srv.URL, "http://", "http://hush:hush@", 1) + "/hush?token=hush"
	id := repeatsInsert(t, d, `INSERT INTO feeds (url, title) VALUES (?, ?) RETURNING id`, address, address)
	if err := NewPoller(d, srv.Client(), nil, 1).PollFeedNow(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	var title, link, canonical string
	if err := d.QueryRow(context.Background(), `
		SELECT f.title, a.url, a.canonical_url FROM articles a JOIN feeds f ON f.id = a.feed_id WHERE f.id = ?`, id).Scan(&title, &link, &canonical); err != nil {
		t.Fatal(err)
	}
	if title != "127.0.0.1" || link != srv.URL+"/" || strings.Contains(canonical, "hush") {
		t.Errorf("title = %q, url = %q, canonical = %q; want the site only", title, link, canonical)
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
		site := "fetch feed from 127.0.0.1: "
		if name == "malformed" {
			site = "fetch feed from an invalid address: "
		}
		if !strings.HasPrefix(got, site) {
			t.Errorf("%s: last_error = %q, want it to start with %q", name, got, site)
		}
	}
}

func TestPollerShortErrorDropsNestedAddresses(t *testing.T) {
	inner := &url.Error{Op: "Get", URL: "/rss?token=hush", Err: errors.New("no such host")}
	got := pollerShortError(fmt.Errorf("fetch feed: %w", &url.Error{Op: "Get", URL: "https://keep.example/rss?token=hush", Err: inner}))
	if got != "fetch feed from keep.example: no such host" {
		t.Errorf("error = %q", got)
	}
}
