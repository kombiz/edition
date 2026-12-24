package api_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/obra/edition/internal/model"
)

func TestOfflineLeadImages(t *testing.T) {
	app := newAPITestApp(t, nil)
	ctx := t.Context()
	f := app.seedFeed(t, ctx, "https://unit.invalid/rss", "Harbor")
	topic := app.seedTopic(t, ctx, "coast", "Coast")
	a := app.seedArticle(t, ctx, f, "a", time.Now().Add(-time.Hour), false)
	b := app.seedArticle(t, ctx, f, "b", time.Now(), false)
	c := app.seedArticle(t, ctx, f, "c", time.Now(), false)
	group := app.seedCluster(t, ctx, "Two reports", a, b)
	app.assignTopic(t, ctx, b, topic)
	app.assignTopic(t, ctx, c, topic)
	app.offlineExec(t, "UPDATE story_clusters SET overview_md='Harbor news' WHERE id=?", group)
	app.offlineExec(t, "UPDATE articles SET content_text='Longer report', content_html=? WHERE id=?", `<img width="1" src="ignore.png"><img src="../private.jpg?token=secret">`, a)
	app.offlineExec(t, "UPDATE articles SET extracted_html=? WHERE id=?", `<img src="other.png">`, b)
	app.offlineExec(t, "UPDATE articles SET source_meta=json_object('image_url',?) WHERE id=?", "https://api.example/private.jpg?token=secret", c)

	// The newspaper preserves citation order while the richer article supplies
	// the same picture as the web topic. Identical leads share a version.
	paper := func() model.PaperSection {
		t.Helper()
		var p model.OfflinePaper
		offlineJSON(t, app.request(t, "GET", "/api/offline/paper", "", nil), &p)
		if len(p.Sections) != 1 {
			t.Fatalf("paper sections: %v", p.Sections)
		}
		return p.Sections[0]
	}
	story := paper()
	if len(story.Sources) != 2 || story.Sources[0] != b || story.Image == nil || story.Image.ArticleID != a {
		t.Fatalf("expected the richer member's image and original source order: %+v", story)
	}
	version := story.Image.Version
	if len(version) != 32 || strings.Trim(version, "0123456789abcdef") != "" {
		t.Fatalf("invalid cache version %q", version)
	}
	var page model.OfflineTopic
	offlineJSON(t, app.request(t, "GET", fmt.Sprintf("/api/offline/topics/%d", topic), "", nil), &page)
	if len(page.Sections) != 2 {
		t.Fatalf("topic sections: %v", page.Sections)
	}
	for _, entry := range page.Sections {
		want := map[string]int64{"story": a, "article": c}[entry.Kind]
		if entry.Image == nil || entry.Image.ArticleID != want || entry.Image.Version != version {
			t.Fatalf("incorrect %s image: %+v", entry.Kind, entry.Image)
		}
	}
	app.offlineExec(t, "UPDATE articles SET content_html=NULL WHERE id=?", a)
	if fallback := paper().Image; fallback == nil || fallback.ArticleID != b || fallback.Version == version {
		t.Fatalf("wrong fallback image: %+v", fallback)
	}
	app.offlineExec(t, "UPDATE articles SET extracted_html=? WHERE id=?", `<img src="file:///invalid.jpg">`, b)
	if ref := paper().Image; ref != nil {
		t.Fatalf("unexpected image: %+v", ref)
	}
}

func TestOfflineImageTruncatedCluster(t *testing.T) {
	app := newAPITestApp(t, nil)
	ctx := t.Context()
	f := app.seedFeed(t, ctx, "https://unit.invalid/rss", "Harbor")
	topic := app.seedTopic(t, ctx, "coast", "Coast")
	var members []int64
	for i := range 33 {
		id := app.seedArticle(t, ctx, f, fmt.Sprint(i), time.Now().Add(-time.Duration(i)*time.Hour), false)
		members = append(members, id)
	}
	app.assignTopic(t, ctx, members[0], topic)
	group := app.seedCluster(t, ctx, "Crowded", members...)
	app.offlineExec(t, "UPDATE story_clusters SET overview_md=? WHERE id=?", strings.Repeat("&", 11000), group)
	app.offlineExec(t, "UPDATE articles SET content_html=? WHERE id=?", `<img src="last.jpg">`, members[32])
	var page model.OfflineTopic
	offlineJSON(t, app.request(t, "GET", fmt.Sprintf("/api/offline/topics/%d", topic), "", nil), &page)
	if len(page.Sections) != 1 || len(page.Sections[0].Sources) != 32 || page.Sections[0].Image != nil {
		t.Fatal("image reference outlived a trimmed source")
	}
}
