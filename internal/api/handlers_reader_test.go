package api_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/obra/edition/internal/api"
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
