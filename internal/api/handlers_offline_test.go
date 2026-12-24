package api_test

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/obra/edition/internal/api"
	"github.com/obra/edition/internal/feeds"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

func offlineJSON(t *testing.T, resp *http.Response, out any) {
	t.Helper()
	body := readAPIResponse(t, resp)
	if resp.StatusCode != 200 || len(body) > 65536 || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("%s status=%d length=%d cache=%q", resp.Request.URL, resp.StatusCode, len(body), resp.Header.Get("Cache-Control"))
	}
	if err := json.Unmarshal(body, out); err != nil {
		t.Fatal(err)
	}
}

func (a *apiTestApp) offlinePage(t *testing.T, cursor string) model.OfflinePage {
	t.Helper()
	var page model.OfflinePage
	offlineJSON(t, a.request(t, "GET", "/api/offline/sync?cursor="+cursor, "", nil), &page)
	if page.NextCursor == "" || page.Generation == "" || page.LibraryID == "" || (page.HasMore && page.NextCursor == cursor) {
		t.Fatal("invalid continuation")
	}
	return page
}

func (a *apiTestApp) offlineBatch(t *testing.T, library model.OfflineLibrary, path string, args any) *http.Response {
	t.Helper()
	key := "article_ids"
	if path == "read" {
		key = "reads"
	}
	return a.requestJSON(t, "POST", "/api/offline/"+path, map[string]any{
		"library_id": library.LibraryID, "generation": library.Generation, key: args,
	})
}

func (a *apiTestApp) offlineResults(t *testing.T, library model.OfflineLibrary, path string, args any) []model.OfflineItem {
	t.Helper()
	var result model.OfflineResults
	offlineJSON(t, a.offlineBatch(t, library, path, args), &result)
	if result.OfflineLibrary != library {
		t.Fatal("incorrect library")
	}
	return result.Results
}

func (a *apiTestApp) offlineExec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := a.db.Exec(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func TestOfflineReadAfterLostReply(t *testing.T) {
	app := newAPITestApp(t, nil)
	phone := *app
	phone.client = &http.Client{}
	ctx := t.Context()
	f := app.seedFeed(t, ctx, "https://unit.invalid", "Feed")
	a := app.seedArticle(t, ctx, f, "a", time.Now(), false)
	b := app.seedArticle(t, ctx, f, "b", time.Now(), false)
	group := app.seedCluster(t, ctx, "headline", a, b)
	library := app.offlinePage(t, "").OfflineLibrary
	first := app.offlineResults(t, library, "revalidate", []int64{a, b})
	if len(first) != 2 || first[0].Article.ClusterID != group || first[0].Article.ReadRevision != 0 {
		t.Fatalf("first: %+v", first)
	}
	input := []model.OfflineRead{{ArticleID: a, ReadRevision: &first[0].Article.ReadRevision}}
	decodeAPIResponse(t, phone.requestJSON(t, "POST", fmt.Sprintf("/api/articles/%d/save", a), map[string]bool{"is_saved": true}), 200, nil)
	app.offlineExec(t, "UPDATE articles SET extracted_text='new body' WHERE id=?", a)
	// Discard the reply after commit. The reader retries with its original observation.
	resp := app.offlineBatch(t, library, "read", input)
	resp.Body.Close()
	readAt := func() string {
		var stamp string
		if err := app.db.QueryRow(ctx, "SELECT read_at FROM articles WHERE id=?", a).Scan(&stamp); err != nil {
			t.Fatal(err)
		}
		return stamp
	}
	stamp := readAt()
	retry := app.offlineResults(t, library, "read", input)[0]
	if retry.Status != "already_read" || !retry.Article.IsSaved || retry.Article.ReadRevision != 1 ||
		stamp != readAt() || app.articleReadState(t, ctx, b) {
		t.Fatalf("lost or duplicate decision: %+v", retry)
	}
	decodeAPIResponse(t, phone.requestJSON(t, "POST", fmt.Sprintf("/api/clusters/%d/read", group), map[string]bool{"is_read": false}), 200, nil)
	input = append(input, model.OfflineRead{ArticleID: b, ReadRevision: &first[1].Article.ReadRevision})
	conflicts := app.offlineResults(t, library, "read", input)
	for i, row := range conflicts {
		if row.Status != "conflict" || row.Article.IsRead || row.Article.ReadRevision != int64(2-i) {
			t.Fatalf("stale read of %d: %+v", i, row)
		}
	}
	input[0].ReadRevision = &conflicts[0].Article.ReadRevision
	fresh := app.offlineResults(t, library, "read", input[:1])[0]
	if fresh.Status != "applied" || fresh.Article.ReadRevision != 3 || !fresh.Article.IsRead || app.articleReadState(t, ctx, b) {
		t.Fatalf("fresh single-source read: %+v", fresh)
	}
	decodeAPIResponse(t, phone.requestJSON(t, "POST", "/api/articles/read-bulk", map[string]any{"article_ids": []int64{b}, "is_read": true}), 200, nil)
	if got := app.offlineResults(t, library, "read", input[1:])[0]; got.Status != "already_read" || got.Article.ReadRevision != 2 {
		t.Fatalf("bulk: %+v", got)
	}
}

func TestOfflineDeletionAndReset(t *testing.T) {
	app := newAPITestApp(t, nil)
	ctx := t.Context()
	f := app.seedFeed(t, ctx, "https://unit.invalid", "Feed")
	a := app.seedArticle(t, ctx, f, "a", time.Now(), false)
	b := app.seedArticle(t, ctx, f, "b", time.Now(), false)
	app.offlineExec(t, "UPDATE articles SET is_saved=1 WHERE id=?", a)
	page := app.offlinePage(t, "")
	lib := page.OfflineLibrary
	unsub := app.request(t, "DELETE", fmt.Sprintf("/api/feeds/%d", f), "", nil)
	if data := readAPIResponse(t, unsub); unsub.StatusCode != 204 || len(data) != 0 {
		t.Fatalf("unsubscribe status %d", unsub.StatusCode)
	}
	app.offlineExec(t, "DELETE FROM articles WHERE id=?", b)
	rows := app.offlineResults(t, lib, "revalidate", []int64{b, a})
	if rows[0].ID != b || rows[0].Status != "missing" || rows[0].Article != nil || rows[1].Status != "present" ||
		rows[1].Article.Subscribed || !rows[1].Article.IsSaved || rows[1].Article.IsRead {
		t.Fatalf("unsubscription: %+v", rows)
	}
	v := int64(0)
	aRead := model.OfflineRead{ArticleID: a, ReadRevision: &v}
	if r := app.offlineResults(t, lib, "read", []model.OfflineRead{{ArticleID: b, ReadRevision: &v}})[0]; r.Status != "missing" {
		t.Fatal(r)
	}
	for _, invalid := range [][]model.OfflineRead{{}, {aRead, aRead}, {aRead, {ArticleID: b}}} {
		decodeAPIError(t, app.offlineBatch(t, lib, "read", invalid), 400)
	}
	wrong := lib
	wrong.LibraryID = "another"
	decodeAPIError(t, app.offlineBatch(t, wrong, "read", []model.OfflineRead{aRead}), 409)
	app.offlineExec(t, "UPDATE offline_library SET generation=lower(hex(randomblob(16)))")
	decodeAPIError(t, app.offlineBatch(t, lib, "read", []model.OfflineRead{aRead}), 409)
	decodeAPIError(t, app.offlineBatch(t, lib, "revalidate", []int64{a}), 409)
	decodeAPIError(t, app.request(t, "GET", "/api/offline/sync?cursor="+page.NextCursor, "", nil), 409)
	if app.articleReadState(t, ctx, a) {
		t.Fatal("invalid batch or wrong library mutated state")
	}
}

func TestOfflineAuthorization(t *testing.T) {
	auth, err := api.NewAuthManager("example", "", "test-secret")
	if err != nil {
		t.Fatal(err)
	}
	app := newAPITestApp(t, auth.WithAPIToken("fixture"))
	for path, method := range map[string]string{"sync": "GET", "paper": "GET", "articles/1": "GET", "read": "POST", "revalidate": "POST"} {
		decodeAPIError(t, app.request(t, method, "/api/offline/"+path, "", nil), http.StatusUnauthorized)
	}
	req, err := http.NewRequest("GET", app.server.URL+"/api/offline/sync", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer fixture")
	resp, err := app.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var page model.OfflinePage
	offlineJSON(t, resp, &page)
}

func TestOfflineText(t *testing.T) {
	app := newAPITestApp(t, nil)
	f := app.seedFeed(t, t.Context(), "https://unit.invalid", "Feed")
	id := app.seedArticle(t, t.Context(), f, "a", time.Now(), false)
	body := strings.Repeat("<", 10239) + "語" + strings.Repeat("🔥&", 180000)
	app.offlineExec(t, "UPDATE articles SET extracted_text=?, content_text='feed' WHERE id=?", body, id)
	lib := app.offlinePage(t, "").OfflineLibrary
	article := func() *model.OfflineArticle { return app.offlineResults(t, lib, "revalidate", []int64{id})[0].Article }
	metadata := article()
	if int64(len(body)) != metadata.BodyBytes {
		t.Fatal("wrong text size")
	}
	path := fmt.Sprintf("/api/offline/articles/%d?version=%s", id, metadata.ContentVersion)
	var joined strings.Builder
	for {
		var chunk model.OfflineText
		offlineJSON(t, app.request(t, "GET", fmt.Sprintf("%s&offset=%d", path, joined.Len()), "", nil), &chunk)
		joined.WriteString(chunk.Text)
		if int64(joined.Len()) != chunk.NextOffset || chunk.Text == "" || chunk.ContentVersion != metadata.ContentVersion {
			t.Fatal("invalid chunk")
		}
		if !chunk.HasMore {
			break
		}
	}
	if joined.String() != body {
		t.Fatal("split text lost data")
	}
	for _, bad := range []string{"-1", "10240", "invalid", "50000000"} {
		decodeAPIError(t, app.request(t, "GET", path+"&offset="+bad, "", nil), 400)
	}
	app.offlineExec(t, "UPDATE articles SET extracted_text='' WHERE id=?", id)
	decodeAPIError(t, app.request(t, "GET", path, "", nil), 409)
	var chunk model.OfflineText
	offlineJSON(t, app.request(t, "GET", fmt.Sprintf("/api/offline/articles/%d?version=%s", id, article().ContentVersion), "", nil), &chunk)
	if chunk.Text != "feed" || chunk.HasMore {
		t.Fatal("missing fallback")
	}
}

func TestOfflineBoundedChanges(t *testing.T) {
	app := newAPITestApp(t, nil)
	f := app.seedFeed(t, t.Context(), "https://unit.invalid", "Feed")
	initial := app.offlinePage(t, "")
	// Saved posts and every member of a large story share the page budget.
	app.offlineExec(t, `WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i<701)
       INSERT INTO articles (feed_id,guid,url,title,content_text,published_at,is_saved)
       SELECT ?,i,'https://unit.invalid/',?,CASE WHEN i<=50 THEN ? ELSE 'body' END,
              '2026-01-01T01:02:03Z',i<=50 FROM n`, f, strings.Repeat("&", 500), strings.Repeat("a", 16384))
	group := app.seedCluster(t, t.Context(), strings.Repeat(">", 400))
	app.offlineExec(t, `INSERT INTO story_cluster_articles(cluster_id,article_id) SELECT ?,id FROM articles`, group)
	first := app.offlinePage(t, initial.NextCursor)
	if !first.HasMore || len(first.Changes) == 0 || len(first.Changes) >= 128 {
		t.Fatalf("expected byte-limited first page, got %d", len(first.Changes))
	}
	// Insert concurrently after the first page. Resume from the previous
	// durable cursor, then fetch changes newer than that pass.
	extra := app.seedArticle(t, t.Context(), f, "late", time.Now(), false)
	cursor := first.NextCursor
	ids := map[int64]bool{}
	saved := 0
	var batch []int64
	page := first
	for {
		for _, row := range page.Changes {
			if row.Article == nil {
				continue
			}
			if ids[row.ID] || row.ID == extra || row.Article.ClusterID != group || row.Article.Headline == "" {
				t.Fatalf("unexpected article %d", row.ID)
			}
			ids[row.ID] = true
			if len(batch) < 16 {
				batch = append(batch, row.ID)
			}
			if row.Article.IsSaved {
				saved++
			}
		}
		cursor = page.NextCursor
		if !page.HasMore {
			break
		}
		page = app.offlinePage(t, cursor)
	}
	if len(ids) != 701 || saved != 50 {
		t.Fatalf("received %d rows, %d saved", len(ids), saved)
	}
	if got := app.offlineResults(t, initial.OfflineLibrary, "revalidate", batch); len(got) != 16 {
		t.Fatalf("got %d results", len(got))
	}
	decodeAPIError(t, app.offlineBatch(t, initial.OfflineLibrary, "revalidate", append(batch, extra)), 400)
	delta := app.offlinePage(t, cursor)
	if len(delta.Changes) != 2 || delta.Changes[0].ID != extra || delta.Changes[1].Feed.UnreadCount != 702 {
		t.Fatalf("delta: %+v", delta)
	}
	if next := app.offlinePage(t, delta.NextCursor); next.HasMore || len(next.Changes) != 0 {
		t.Fatal("unchanged library produced more data")
	}
}

func TestOfflinePollingAndPruning(t *testing.T) {
	app := newAPITestApp(t, nil)
	ctx := t.Context()
	var version atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := version.Load()
		w.Header().Set("Content-Type", "application/atom+xml")
		fmt.Fprintf(w, `<feed xmlns="http://www.w3.org/2005/Atom"><title>Daily</title>
         <entry><id>same-source</id><title>Edition %d</title><updated>%s</updated>
         <link href="https://unit.invalid/post"/><content>Content %d</content></entry></feed>`,
			v, time.Now().UTC().Add(time.Duration(v)*time.Hour).Truncate(time.Hour).Format(time.RFC3339), v)
	}))
	defer srv.Close()
	f := app.seedFeed(t, ctx, srv.URL, srv.URL)
	poller := feeds.NewPoller(app.db, srv.Client(), nil, 1)
	page := app.offlinePage(t, "")
	next := func() {
		page = app.offlinePage(t, page.NextCursor)
	}
	poll := func(v int32) {
		version.Store(v)
		if err := poller.PollFeedNow(ctx, f); err != nil {
			t.Fatal(err)
		}
		next()
	}
	poll(1)
	if len(page.Changes) != 2 || page.Changes[0].Article == nil || page.Changes[1].Feed.Title != "Daily" || page.Changes[1].Feed.UnreadCount != 1 {
		t.Fatalf("new entry: %+v", page.Changes)
	}
	original := page.Changes[0]
	poll(2)
	if len(page.Changes) != 1 || page.Changes[0].ID != original.ID || page.Changes[0].Article.Title != "Edition 2" ||
		page.Changes[0].Article.ContentVersion == original.Article.ContentVersion || page.Changes[0].Article.ReadRevision != 0 {
		t.Fatalf("edited entry: %+v", page.Changes)
	}
	poll(2)
	if len(page.Changes) != 0 {
		t.Fatal("unchanged poll moved the cursor")
	}
	result, err := service.NewRetentionService(app.db).Prune(ctx, service.PruneOptions{UnreadArticleDays: 1, Now: time.Now().Add(72 * time.Hour)})
	if err != nil || result.ArticlesDeleted != 1 {
		t.Fatalf("prune: %+v %v", result, err)
	}
	poll(3)
	if len(page.Changes) != 2 || page.Changes[0].ID <= original.ID {
		t.Fatalf("reused pruned id: %+v", page.Changes)
	}
	stale := []model.OfflineRead{{ArticleID: original.ID, ReadRevision: &original.Article.ReadRevision}}
	if row := app.offlineResults(t, page.OfflineLibrary, "read", stale)[0]; row.Status != "missing" || app.articleReadState(t, ctx, page.Changes[0].ID) {
		t.Fatal("read of pruned source affected the replacement")
	}
}

func TestOfflineMetadataChanges(t *testing.T) {
	app := newAPITestApp(t, nil)
	ctx := t.Context()
	f := app.seedFeed(t, ctx, "https://unit.invalid", "One")
	id := app.seedArticle(t, ctx, f, "a", time.Now(), false)
	page := app.offlinePage(t, "")
	next := func() model.OfflineItem {
		page = app.offlinePage(t, page.NextCursor)
		if len(page.Changes) != 1 {
			t.Fatalf("changes: %+v", page.Changes)
		}
		return page.Changes[0]
	}
	decodeAPIResponse(t, app.requestJSON(t, "POST", fmt.Sprintf("/api/articles/%d/save", id), map[string]bool{"is_saved": true}), 200, nil)
	if row := next().Article; !row.IsSaved || row.SavedAt == "" || row.ReadRevision != 0 {
		t.Fatalf("saved: %+v", row)
	}
	app.offlineExec(t, "INSERT INTO categories(id,name) VALUES(10,'News')")
	app.offlineExec(t, "UPDATE feeds SET title='Two',category_id=10 WHERE id=?", f)
	if row := next().Feed; row.Title != "Two" || row.Category != "News" {
		t.Fatalf("feed: %+v", row)
	}
	app.offlineExec(t, "UPDATE categories SET name='Updates' WHERE id=10")
	if row := next().Feed; row.Category != "Updates" {
		t.Fatalf("category: %+v", row)
	}
	group := app.seedCluster(t, ctx, "Story", id)
	if row := next().Article; row.ClusterID != group || row.Headline != "Story" {
		t.Fatalf("group: %+v", row)
	}
	app.offlineExec(t, "UPDATE story_clusters SET headline='Another' WHERE id=?", group)
	if row := next().Article; row.Headline != "Another" {
		t.Fatalf("headline: %+v", row)
	}
	app.offlineExec(t, "DELETE FROM story_clusters WHERE id=?", group)
	if row := next().Article; row.ClusterID != 0 || row.Headline != "" {
		t.Fatalf("ungrouped: %+v", row)
	}
}

func TestOfflineReadBatchInterruption(t *testing.T) {
	app := newAPITestApp(t, nil)
	ctx := t.Context()
	f := app.seedFeed(t, ctx, "https://unit.invalid", "Feed")
	a := app.seedArticle(t, ctx, f, "a", time.Now(), false)
	b := app.seedArticle(t, ctx, f, "b", time.Now(), false)
	page := app.offlinePage(t, "")
	v := int64(0)
	reads := []model.OfflineRead{{ArticleID: a, ReadRevision: &v}, {ArticleID: b, ReadRevision: &v}}
	// A failure on the second write must also roll back the earlier article,
	// read revision and catalog entries in this transaction.
	app.offlineExec(t, `CREATE TRIGGER interrupt_read BEFORE UPDATE OF is_read ON articles
        WHEN OLD.guid='b' BEGIN SELECT RAISE(ABORT,'interrupted read'); END`)
	decodeAPIError(t, app.offlineBatch(t, page.OfflineLibrary, "read", reads), 500)
	if delta := app.offlinePage(t, page.NextCursor); len(delta.Changes) != 0 || app.articleReadState(t, ctx, a) {
		t.Fatal("incomplete batch left a permanent change")
	}
	app.offlineExec(t, "DROP TRIGGER interrupt_read")
	for _, result := range app.offlineResults(t, page.OfflineLibrary, "read", reads) {
		if result.Status != "applied" || result.Article.ReadRevision != 1 {
			t.Fatalf("retry failed: %+v", result)
		}
	}
}

func TestOfflineDownloadBatch(t *testing.T) {
	app := newAPITestApp(t, nil)
	f := app.seedFeed(t, t.Context(), "https://unit.invalid", "Feed")
	ids := []int64{}
	for _, key := range []string{"small", "large", "known", "empty", "escaped", "overflow"} {
		ids = append(ids, app.seedArticle(t, t.Context(), f, key, time.Now(), false))
	}
	app.offlineExec(t, "UPDATE articles SET content_text='',extracted_text=NULL")
	text := strings.Repeat("港 bay ", 800)
	app.offlineExec(t, "UPDATE articles SET extracted_text=? WHERE id=? OR id=?", text, ids[0], ids[2])
	app.offlineExec(t, "UPDATE articles SET content_text=? WHERE id=?", strings.Repeat("x", 70000), ids[1])
	app.offlineExec(t, "UPDATE articles SET content_text=? WHERE id=? OR id=?", strings.Repeat("<", 8000), ids[4], ids[5])
	lib := app.offlinePage(t, "").OfflineLibrary
	rows := app.offlineResults(t, lib, "revalidate", ids)
	versions := []string{"", "", "", "", "", ""}
	versions[2] = rows[2].Article.ContentVersion
	args := map[string]any{"library_id": lib.LibraryID, "generation": lib.Generation, "article_ids": ids, "known_versions": versions}
	body, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest("POST", app.server.URL+"/api/offline/revalidate", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept-Encoding", "deflate")
	resp, err := app.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Encoding") != "deflate" {
		t.Fatalf("batch status %d, encoding %q", resp.StatusCode, resp.Header.Get("Content-Encoding"))
	}
	reader, err := zlib.NewReader(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	plain, err := io.ReadAll(reader)
	if err != nil || len(plain) > service.OfflineMaxBytes {
		t.Fatalf("decoded %d bytes, %v", len(plain), err)
	}
	var result struct {
		Results []struct{ Article struct{ Text *string } }
	}
	if err := json.Unmarshal(plain, &result); err != nil {
		t.Fatal(err)
	}
	got := result.Results
	if len(got) != len(ids) || got[0].Article.Text == nil || *got[0].Article.Text != text || got[1].Article.Text != nil ||
		got[2].Article.Text != nil || got[3].Article.Text == nil || *got[3].Article.Text != "" || got[4].Article.Text == nil || len(*got[4].Article.Text) != 8000 || got[5].Article.Text != nil {
		t.Fatal("incorrect inline or deferred bodies")
	}
	args["known_versions"] = versions[:1]
	decodeAPIError(t, app.requestJSON(t, "POST", "/api/offline/revalidate", args), 400)
}

func TestOfflineTopicContinueAfterRead(t *testing.T) {
	app := newAPITestApp(t, nil)
	ctx := t.Context()
	f := app.seedFeed(t, ctx, "https://unit.invalid/rss", "Harbor")
	topic := app.seedTopic(t, ctx, "harbor", "Harbor")
	for i := range 55 {
		a := app.seedArticle(t, ctx, f, fmt.Sprintf("report%d", i), time.Now().Add(-time.Duration(i)*time.Hour), false)
		app.assignTopic(t, ctx, a, topic)
	}
	page := func(cursor string) model.OfflineTopic {
		t.Helper()
		var p model.OfflineTopic
		offlineJSON(t, app.request(t, "GET", fmt.Sprintf("/api/offline/topics/%d?cursor=%s", topic, cursor), "", nil), &p)
		return p
	}
	first := page("")
	if len(first.Sections) != 50 || first.NextCursor == "" {
		t.Fatal("expected first ranked batch")
	}
	next := page(first.NextCursor)
	// A cached offset from the same web ranking remains readable.
	var web model.StreamPage
	response := app.request(t, "GET", fmt.Sprintf("/api/stream?scope=topic&id=%d&filter=unread&sort=ranked", topic), "", nil)
	if err := json.Unmarshal(readAPIResponse(t, response), &web); err != nil {
		t.Fatal(err)
	}
	old := page(web.NextCursor)
	if len(old.Sections) != 5 || old.Sections[0].Sources[0] != next.Sections[0].Sources[0] {
		t.Fatal("saved cursor lost the continuation")
	}
	app.offlineExec(t, "UPDATE articles SET is_read=1 WHERE id IN (?,?)", first.Sections[0].Sources[0], first.Sections[49].Sources[0])
	resumed := page(first.NextCursor)
	if len(resumed.Sections) != len(next.Sections) || resumed.Sections[0].Sources[0] != next.Sections[0].Sources[0] {
		t.Fatalf("read decisions moved the boundary, got %d remaining items, want %d", len(resumed.Sections), len(next.Sections))
	}
}

func TestOfflineTopic(t *testing.T) {
	app := newAPITestApp(t, nil)
	ctx := t.Context()
	f := app.seedFeed(t, ctx, "https://unit.invalid/rss", "Harbor")
	world := app.seedTopic(t, ctx, "world", "World")
	coast := app.seedTopic(t, ctx, "coast", "Coast")
	for i := 0; i < 6; i++ {
		at := time.Now().Add(-time.Duration(i) * time.Hour)
		a := app.seedArticle(t, ctx, f, fmt.Sprintf("item%d", i), at, i == 5)
		app.assignTopic(t, ctx, a, world)
		if i == 0 || i == 5 {
			continue
		}
		b := app.seedArticle(t, ctx, f, fmt.Sprintf("member%d", i), at, false)
		app.assignTopic(t, ctx, b, coast)
		id := app.seedCluster(t, ctx, fmt.Sprintf("News %d", i), a, b)
		if i != 1 {
			text := strings.Repeat("News. ", 4500)
			if i == 2 {
				text = strings.Repeat("海 & ", 20000)
			}
			app.offlineExec(t, "UPDATE story_clusters SET overview_md=? WHERE id=?", text, id)
		}
	}
	for _, topic := range []int64{world, coast} {
		var web model.StreamPage
		response := app.request(t, "GET", fmt.Sprintf("/api/stream?scope=topic&id=%d&filter=unread&sort=ranked", topic), "", nil)
		if err := json.Unmarshal(readAPIResponse(t, response), &web); err != nil {
			t.Fatal(err)
		}
		if len(web.Items) != map[int64]int{world: 5, coast: 4}[topic] {
			t.Fatalf("wrong web fixture %d", len(web.Items))
		}
		var got []model.PaperSection
		cursor := ""
		for n := 0; n < 6; n++ {
			var page struct {
				model.OfflineLibrary
				TopicID    int64 `json:"topic_id"`
				Sections   []model.PaperSection
				NextCursor string `json:"next_cursor"`
			}
			offlineJSON(t, app.request(t, "GET", fmt.Sprintf("/api/offline/topics/%d?cursor=%s", topic, cursor), "", nil), &page)
			if page.TopicID != topic || len(page.Sections) == 0 || page.OfflineLibrary != app.offlinePage(t, "").OfflineLibrary {
				t.Fatal("wrong identity or empty page")
			}
			got = append(got, page.Sections...)
			if page.NextCursor == "" {
				if n == 0 {
					t.Fatal("expected several bounded pages")
				}
				break
			}
			cursor = page.NextCursor
		}
		if len(got) != len(web.Items) {
			t.Fatalf("got %d items, want %d", len(got), len(web.Items))
		}
		for i, item := range web.Items {
			s := got[i]
			if s.Title != item.Headline || len(s.Credits) != len(s.Sources) {
				t.Fatalf("rank or credits lost at %d", i)
			}
			if item.Kind == "article" {
				if s.Kind != "article" || len(s.Sources) != 1 || s.Sources[0] != item.ID {
					t.Fatal("missing single article")
				}
			} else if s.Kind != "story" || len(s.Sources) != 2 || s.Sources[0] != item.Articles[0].ID || s.Sources[1] != item.Articles[1].ID {
				t.Fatal("wrong cluster members")
			}
		}
	}
}

func TestOfflinePaper(t *testing.T) {
	app := newAPITestApp(t, nil)
	f := app.seedFeed(t, t.Context(), "https://unit.invalid", "Feed")
	a := app.seedArticle(t, t.Context(), f, "a", time.Now(), false)
	b := app.seedArticle(t, t.Context(), f, "b", time.Now(), false)
	group := app.seedCluster(t, t.Context(), "Two views", a, b)
	world := app.seedTopic(t, t.Context(), "world", "World")
	coast := app.seedTopic(t, t.Context(), "coast", "Coast")
	app.offlineExec(t, "UPDATE feeds SET kind='social' WHERE id=?", f)
	app.offlineExec(t, "UPDATE articles SET source_meta=json_object('site_name','Harbor news') WHERE id=?", a)
	app.assignTopic(t, t.Context(), a, world)
	app.assignTopic(t, t.Context(), a, coast)
	app.assignTopic(t, t.Context(), b, coast)
	app.offlineExec(t, "UPDATE articles SET url='https://unit.invalid/report',title='Harbor report' WHERE id=?", a)
	app.offlineExec(t, "UPDATE story_clusters SET overview_md='Coverage from the [harbor](https://unit.invalid/report)' WHERE id=?", group)
	app.offlineExec(t, "INSERT INTO editions(title,period_start,period_end,summary_md,summary_html,source_article_count) VALUES ('Thursday','2026-12-23','2026-12-24','*News* today','',2)")
	app.offlineExec(t, "INSERT INTO edition_topic_briefs(edition_id,topic_name,topic_slug,summary_md,summary_html,cited_article_ids) SELECT id,'World','world','International news','',json_array(?) FROM editions", a)
	app.offlineExec(t, "UPDATE edition_topic_briefs SET topic_id=?", world)
	app.offlineExec(t, "INSERT INTO edition_topic_briefs(edition_id,topic_id,topic_name,topic_slug,summary_md,summary_html,sort_order) SELECT id,?,'Coast','coast','Rising tides','',1 FROM editions", coast)
	var got struct {
		model.OfflineLibrary
		Sections []struct {
			TopicID                  int64 `json:"topic_id"`
			Unread                   int   `json:"unread_count"`
			Kind, Title, Text, Topic string
			Credits                  []struct{ Outlet, Title string }
			Sources                  []int64
		}
	}
	offlineJSON(t, app.request(t, "GET", "/api/offline/paper", "", nil), &got)
	if got.OfflineLibrary != app.offlinePage(t, "").OfflineLibrary || len(got.Sections) != 4 {
		t.Fatal("expected front page, topic and cluster")
	}
	s := got.Sections
	if s[1].TopicID != world || s[2].TopicID != coast || s[1].Unread != 1 || s[2].Unread != 1 {
		t.Fatal("missing topic link or current unread count")
	}
	if s[0].Title != "Thursday" || s[0].Text != "*News* today" || s[1].Kind != "topic" || len(s[1].Sources) != 1 || s[1].Sources[0] != a ||
		s[3].Kind != "story" || s[3].Topic != "Coast" || len(s[3].Sources) != 2 ||
		len(s[3].Credits) != 2 || s[3].Credits[1].Title != "Harbor report" || s[3].Credits[1].Outlet != "Harbor news" ||
		s[3].Sources[1] != a || s[3].Text != fmt.Sprintf("Coverage from the [harbor](article:%d)", a) {
		t.Fatal("lost briefing or citations")
	}
	if app.articleReadState(t, t.Context(), a) {
		t.Fatal("opening the newspaper marked a source read")
	}

	// Under pressure the first story in a different section should beat
	// a second, newer story in a busy section. Keep unassigned stories too.
	for i := 0; i < 5; i++ {
		article := app.seedArticle(t, t.Context(), f, fmt.Sprintf("extra-%d", i), time.Now(), false)
		g := app.seedCluster(t, t.Context(), fmt.Sprintf("Story %d", i), article)
		if i == 0 {
			app.assignTopic(t, t.Context(), article, coast)
		} else if i != 1 {
			app.assignTopic(t, t.Context(), article, world)
		}
		app.offlineExec(t, "UPDATE story_clusters SET overview_md=? WHERE id=?", strings.Repeat("a", 19000), g)
	}
	offlineJSON(t, app.request(t, "GET", "/api/offline/paper", "", nil), &got)
	stories := got.Sections[3:]
	if len(stories) != 4 || stories[0].Topic != "World" || stories[1].Topic != "Coast" ||
		stories[2].Topic != "Coast" || stories[3].Topic != "" {
		t.Fatal("expected topic order, balanced selection and unassigned stories")
	}
}
