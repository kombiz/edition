package api_test

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/obra/edition/internal/api"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

const (
	readerRoot  = "/api/greader.php"
	readerPath  = readerRoot + "/reader/api/0/"
	statePrefix = "user/-/state/com.google/"
	listPath    = readerPath + "stream/items/ids?output=json&s=" + statePrefix
)

func newReaderApp(t *testing.T) (*apiTestApp, string) {
	t.Helper()
	auth, err := api.NewAuthManager("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	app := newAPITestApp(t, auth)
	tokens := service.NewTokenService(app.db)
	auth.WithTokenVerifier(tokens)
	_, token, err := tokens.CreateToken(t.Context(), "Disposable reader", nil)
	if err != nil {
		t.Fatal(err)
	}
	return app, token
}

func (a *apiTestApp) readerRequest(t *testing.T, path, authorization string, form url.Values) *http.Response {
	t.Helper()
	method := http.MethodGet
	if form != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequest(method, a.server.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", authorization)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := a.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestReaderDiscovery(t *testing.T) {
	app, token := newReaderApp(t)
	auth := "Bearer " + token
	ctx := t.Context()
	now := time.Now()
	feed := app.seedFeed(t, ctx, "https://news.invalid/rss", "Bulletin")
	app.offlineExec(t, "INSERT INTO categories(id,name) VALUES(10,'Local')")
	app.offlineExec(t, "UPDATE feeds SET category_id=10 WHERE id=?", feed)
	previous := app.seedArticle(t, ctx, feed, "previous", now, false)
	app.seedArticle(t, ctx, feed, "read", now, true)
	latest := app.seedArticle(t, ctx, feed, "latest", now, false)
	archived := app.seedFeed(t, ctx, "https://archive.invalid/rss", "Archive")
	item := app.seedArticle(t, ctx, archived, "retained", now, false)
	app.offlineExec(t, "UPDATE articles SET is_saved=1 WHERE id=?", item)
	app.offlineExec(t, "UPDATE feeds SET unsubscribed_at=CURRENT_TIMESTAMP WHERE id=?", archived)
	get := func(path string, out any) {
		t.Helper()
		decodeAPIResponse(t, app.readerRequest(t, path, auth, nil), 200, out)
	}

	var subs struct {
		Subscriptions []struct {
			ID, Title  string
			Categories []struct{ ID, Label string }
		}
	}
	get(readerPath+"subscription/list?output=json", &subs)
	if len(subs.Subscriptions) != 1 {
		t.Fatal("subscription count")
	}
	sub := subs.Subscriptions[0]
	if sub.ID != fmt.Sprintf("feed/%d", feed) || sub.Title != "Bulletin" ||
		len(sub.Categories) != 1 || sub.Categories[0].Label != "Local" {
		t.Fatal("subscription identity and category")
	}
	var tags struct{ Tags []struct{ ID, Type string } }
	get(readerPath+"tag/list", &tags)
	if len(tags.Tags) != 2 || tags.Tags[1].ID != sub.Categories[0].ID || tags.Tags[1].Type != "folder" {
		t.Fatal("folder missing")
	}

	type page struct {
		ItemRefs     []struct{ ID string }
		Continuation *string
	}
	one := func(path string, want int64) *string {
		t.Helper()
		var items page
		get(path, &items)
		if len(items.ItemRefs) != 1 || items.ItemRefs[0].ID != fmt.Sprint(want) {
			t.Fatal("unexpected items")
		}
		return items.Continuation
	}
	unread := listPath + "reading-list&xt=" + statePrefix + "read&n=1"
	cursor := one(unread, latest)
	if cursor == nil {
		t.Fatal("missing continuation")
	}
	app.seedArticle(t, ctx, feed, "arrived", now, false)
	app.offlineExec(t, "DELETE FROM articles WHERE id=?", latest)
	if one(unread+"&c="+*cursor, previous) != nil {
		t.Fatal("unexpected continuation")
	}
	one(listPath+"starred&n=128", item)
	var empty page
	get(readerPath+"stream/items/ids?s="+sub.ID+"&ot=4102444800", &empty)
	if empty.ItemRefs == nil || len(empty.ItemRefs) != 0 {
		t.Fatal("expected empty page")
	}
	for _, suffix := range []string{"&n=0", "&n=1001", "&xt=unknown", "&c=-1", "&ot=junk"} {
		decodeAPIError(t, app.readerRequest(t, listPath+"reading-list"+suffix, auth, nil), 400)
	}
}

func (a *apiTestApp) readerText(t *testing.T, path, auth string, form url.Values, status int) string {
	t.Helper()
	resp := a.readerRequest(t, path, auth, form)
	payload := readAPIResponse(t, resp)
	if resp.StatusCode != status || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("Reader status %d, want %d and no-store", resp.StatusCode, status)
	}
	return strings.TrimSpace(string(payload))
}

func (a *apiTestApp) readerLogin(t *testing.T, password string) (string, string) {
	t.Helper()
	reply := a.readerText(t, readerRoot+"/accounts/ClientLogin", "", url.Values{"Email": {"edition"}, "Passwd": {password}}, 200)
	token, found := strings.CutPrefix(reply, "Auth=")
	if !found || token == "" || strings.ContainsAny(token, "=\n") {
		t.Fatal("invalid ClientLogin response")
	}
	auth := "GoogleLogin auth=" + token
	return auth, a.readerText(t, readerPath+"token", auth, nil, 200)
}

func TestReaderCredentials(t *testing.T) {
	app, password := newReaderApp(t)
	path := readerPath + "subscription/list"
	app.readerText(t, path, "", nil, 401)
	app.readerText(t, path, "GoogleLogin auth=?", nil, 401)
	app.readerText(t, readerRoot+"/accounts/ClientLogin", "", url.Values{"Email": {"edition"}, "Passwd": {"incorrect"}}, 403)
	auth, writeToken := app.readerLogin(t, password)
	other := service.NewTokenService(app.db)
	_, password2, err := other.CreateToken(t.Context(), "second reader", nil)
	if err != nil {
		t.Fatal(err)
	}
	second, _ := app.readerLogin(t, password2)
	for _, bad := range []string{"", writeToken} {
		app.readerText(t, readerPath+"edit-tag", second, url.Values{"T": {bad}}, 403)
	}
	app.readerText(t, path, auth, nil, 200)
	app.offlineExec(t, "DELETE FROM api_tokens")
	app.readerText(t, path, auth, nil, 401)
	app.readerText(t, path, "Bearer "+password, nil, 401)
}

func TestReaderContentAndState(t *testing.T) {
	app, password := newReaderApp(t)
	auth, writeToken := app.readerLogin(t, password)
	ctx := t.Context()
	feed := app.seedFeed(t, ctx, "https://pilot.invalid/rss", "Pilot")
	id := app.seedArticle(t, ctx, feed, "story", time.Now(), false)
	other := app.seedArticle(t, ctx, feed, "plain", time.Now(), false)
	app.offlineExec(t, "UPDATE articles SET content_html='<b>Report</b>' WHERE id=?", id)
	app.offlineExec(t, "UPDATE articles SET content_text='A < B' WHERE id=?", other)
	manual := app.seedFeed(t, ctx, "https://saved.invalid/", "Bookmarks")
	app.offlineExec(t, "UPDATE feeds SET kind='manual' WHERE id=?", manual)
	bookmark := app.seedArticle(t, ctx, manual, "link", time.Now(), false)
	app.offlineExec(t, "UPDATE articles SET is_saved=1 WHERE id=?", bookmark)
	item := func(id int64) string { return fmt.Sprintf("tag:google.com,2005:reader/item/%016x", id) }
	library := app.offlinePage(t, "").OfflineLibrary
	first := app.offlineResults(t, library, "revalidate", []int64{id})[0]
	edit := func(op, state string, items ...string) {
		t.Helper()
		form := url.Values{"T": {writeToken}, op: {statePrefix + state}, "i": items}
		if app.readerText(t, readerPath+"edit-tag", auth, form, 200) != "OK" {
			t.Fatal("edit not acknowledged")
		}
	}
	edit("a", "starred", item(id))
	saved := app.offlineResults(t, library, "revalidate", []int64{id})[0].Article
	if !saved.IsSaved || saved.ReadRevision != first.Article.ReadRevision {
		t.Fatal("star modified read decision")
	}
	edit("a", "read", item(id), item(other))
	type entry struct {
		ID         string
		Summary    struct{ Content string }
		Origin     struct{ StreamID string }
		Categories []string
	}
	var data struct{ Items []entry }
	form := url.Values{"T": {writeToken}, "i": {item(other), item(id), item(98765)}}
	decodeAPIResponse(t, app.readerRequest(t, readerPath+"stream/items/contents", auth, form), 200, &data)
	if len(data.Items) != 2 || data.Items[0].Summary.Content != "A &lt; B" {
		t.Fatal("batch missing or unsafe text fallback")
	}
	post := data.Items[1]
	if post.ID != item(id) || post.Summary.Content != "<b>Report</b>" || post.Origin.StreamID != fmt.Sprintf("feed/%d", feed) ||
		!slices.Contains(post.Categories, statePrefix+"read") || !slices.Contains(post.Categories, statePrefix+"starred") {
		t.Fatal("article does not match its subscription and state")
	}
	edit("r", "read", item(id))
	retry := []model.OfflineRead{{ArticleID: id, ReadRevision: &first.Article.ReadRevision}}
	if app.offlineResults(t, library, "read", retry)[0].Status != "conflict" {
		t.Fatal("stale offline read overwrote NetNewsWire unread")
	}
	edit("r", "starred", item(id), item(bookmark))
	flags := app.offlineResults(t, library, "revalidate", []int64{id, other, bookmark})
	if flags[0].Article.IsSaved || flags[0].Article.IsRead || !flags[1].Article.IsRead || flags[2].Article == nil || !flags[2].Article.IsSaved {
		t.Fatal("unexpected post state or lost bookmark")
	}
	invalid := url.Values{"T": {writeToken}, "a": {statePrefix + "read"}, "i": {item(id), "bogus"}}
	decodeAPIError(t, app.readerRequest(t, readerPath+"edit-tag", auth, invalid), 400)
	if app.offlineResults(t, library, "revalidate", []int64{id})[0].Article.IsRead {
		t.Fatal("malformed batch applied a partial edit")
	}
}
