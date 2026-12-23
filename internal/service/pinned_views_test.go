package service_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/obra/edition/internal/config"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

var pinnedViewFeatures = config.Features{AITags: true, TagTaxonomy: true, PersonalTags: true, PinnedViews: true}

func TestPinnedViews(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewStreamService(d).WithFeatures(pinnedViewFeatures)
	feed := seedFeed(t, d, "Harbor Ledger")
	topic := seedTopic(t, d, "power-grid", "Power grid")
	retired := seedTopic(t, d, "retired", "Retired")
	execSeed(t, d, `UPDATE topics SET status = 'archived' WHERE id = ?`, retired)

	pin := func(v service.PinnedView) []service.PinnedView {
		t.Helper()
		views, err := svc.PinView(ctx, v)
		if err != nil {
			t.Fatalf("PinView(%+v): %v", v, err)
		}
		return views
	}
	energy := service.PinnedView{Scope: "all", Tag: "energy", Filter: "unread", Sort: "ranked"}
	pin(energy)
	pin(service.PinnedView{Scope: "topic", ScopeID: topic, Tag: "energy", Filter: "all", Sort: "chrono"})
	pin(service.PinnedView{Scope: "feed", ScopeID: feed, Filter: "unread", Sort: "chrono"})
	views := pin(energy) // pinning twice changes nothing
	want := []service.PinnedView{
		{Scope: "all", Tag: "energy", Filter: "unread", Sort: "ranked"},
		{Scope: "topic", ScopeID: topic, Title: "Power grid", Tag: "energy", Filter: "all", Sort: "chrono"},
		{Scope: "feed", ScopeID: feed, Title: "Harbor Ledger", Filter: "unread", Sort: "chrono"},
	}
	for i := range views {
		if i < len(want) {
			want[i].ID = views[i].ID
		}
	}
	if !slices.Equal(views, want) {
		t.Fatalf("views = %+v, want %+v", views, want)
	}

	for _, tc := range []struct {
		view service.PinnedView
		want error
	}{
		{service.PinnedView{Scope: "all", Filter: "unread", Sort: "ranked"}, service.ErrInvalidInput},                               // no subject
		{service.PinnedView{Scope: "all", ScopeID: feed, Tag: "energy", Filter: "unread", Sort: "ranked"}, service.ErrInvalidInput}, // All has no ID
		{service.PinnedView{Scope: "all", Tag: "Energy!", Filter: "unread", Sort: "ranked"}, service.ErrInvalidInput},
		{service.PinnedView{Scope: "social", Tag: "energy", Filter: "unread", Sort: "ranked"}, service.ErrInvalidInput},
		{service.PinnedView{Scope: "all", Tag: "energy", Filter: "updates", Sort: "ranked"}, service.ErrInvalidInput},
		{service.PinnedView{Scope: "all", Tag: "energy", Filter: "all", Sort: "shares"}, service.ErrInvalidInput},
		{service.PinnedView{Scope: "feed", Filter: "all", Sort: "ranked"}, service.ErrInvalidInput}, // no feed named
		{service.PinnedView{Scope: "saved", Filter: "all", Sort: "chrono"}, service.ErrInvalidInput},
		{service.PinnedView{Scope: "feed", ScopeID: loadManualFeedID(t, d), Filter: "all", Sort: "ranked"}, service.ErrNotFound}, // holds saved pages
		{service.PinnedView{Scope: "topic", ScopeID: 9999, Filter: "all", Sort: "ranked"}, service.ErrNotFound},
		{service.PinnedView{Scope: "topic", ScopeID: retired, Filter: "all", Sort: "ranked"}, service.ErrNotFound},
		{service.PinnedView{Scope: "feed", ScopeID: 9999, Filter: "all", Sort: "ranked"}, service.ErrNotFound},
	} {
		if _, err := svc.PinView(ctx, tc.view); !errors.Is(err, tc.want) {
			t.Errorf("PinView(%+v) = %v, want %v", tc.view, err, tc.want)
		}
	}

	// Without tags, only the views that need none are left.
	noTags := service.NewStreamService(d).WithFeatures(config.Features{PinnedViews: true})
	if got, err := noTags.ListPinnedViews(ctx); err != nil || len(got) != 1 || got[0].Scope != "feed" {
		t.Errorf("without tags = %+v, %v", got, err)
	}

	if _, err := noTags.PinView(ctx, energy); !errors.Is(err, service.ErrInvalidInput) {
		t.Errorf("pinning a tag without tags = %v", err)
	}

	// A renamed tag shows its new name, and deleting a topic takes its pin along.
	execSeed(t, d, `INSERT INTO tag_rules (slug, alias_of) VALUES ('energy', 'power')`)
	execSeed(t, d, `DELETE FROM topics WHERE id = ?`, topic)
	views, err := svc.ListPinnedViews(ctx)
	if err != nil || len(views) != 2 || views[0].Tag != "power" || views[1].Scope != "feed" {
		t.Fatalf("after rename and delete = %+v, %v", views, err)
	}
	// Pinning it again, by its new or its old name, adds nothing.
	for _, tag := range []string{"power", "energy"} {
		again := energy
		again.Tag = tag
		if got := pin(again); !slices.Equal(got, views) {
			t.Errorf("pinning %q again = %+v, want %+v", tag, got, views)
		}
	}
	// A new pin takes the current name, and Saved is a view of its own.
	saved := pin(service.PinnedView{Scope: "saved", Tag: "energy", Filter: "all", Sort: "chrono"})
	if len(saved) != 3 || saved[2].Tag != "power" || saved[2].Scope != "saved" {
		t.Fatalf("saved view = %+v", saved)
	}
	if _, err := svc.UnpinView(ctx, saved[2].ID); err != nil {
		t.Fatal(err)
	}
	// An unsubscribed feed's pin is hidden and returns with the feed.
	execSeed(t, d, `UPDATE feeds SET unsubscribed_at = ? WHERE id = ?`, db.Now(), feed)
	if got, err := svc.ListPinnedViews(ctx); err != nil || len(got) != 1 {
		t.Errorf("after unsubscribing = %+v, %v", got, err)
	}
	execSeed(t, d, `UPDATE feeds SET unsubscribed_at = NULL WHERE id = ?`, feed)
	if got, err := svc.ListPinnedViews(ctx); err != nil || !slices.Equal(got, views) {
		t.Errorf("after subscribing again = %+v, %v", got, err)
	}
	execSeed(t, d, `DELETE FROM feeds WHERE id = ?`, feed)
	if got, err := svc.UnpinView(ctx, views[0].ID); err != nil || len(got) != 0 {
		t.Errorf("after unpinning = %+v, %v", got, err)
	}
}

func TestTagMatchSaysWhy(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewStreamService(d).WithFeatures(pinnedViewFeatures)
	now := time.Now().UTC()
	feed := seedFeed(t, d, "Harbor Ledger")
	execSeed(t, d, `INSERT INTO tag_rules (slug, alias_of, parent_slug) VALUES ('energy', NULL, NULL), ('grid-storage', NULL, 'energy'), ('grid-batteries', 'grid-storage', NULL)`)
	topic := seedTopic(t, d, "energy", "Energy news")

	mine := seedArticle(t, d, feed, articleSpec{Title: "Mine", PublishedAt: now})
	narrow := seedArticle(t, d, feed, articleSpec{Title: "Narrow", PublishedAt: now})
	member := seedArticle(t, d, feed, articleSpec{Title: "Member", PublishedAt: now})
	other := seedArticle(t, d, feed, articleSpec{Title: "Other member", PublishedAt: now})
	seedCluster(t, d, "Grouped", now, member, other)
	execSeed(t, d, `INSERT INTO story_ai_enrichment (kind, target_id, ai_tags_json) VALUES
		('article', ?, '["energy","ferries"]'), ('article', ?, '["ferries","grid-batteries"]')`, mine, narrow)
	execSeed(t, d, `INSERT INTO article_topics (article_id, topic_id, confidence) VALUES (?, ?, 0.9)`, other, topic)
	setTag(t, svc, "article", mine, "energy", true, "energy")

	want := map[string]model.TagMatch{
		"Mine":    {Kind: "mine", Name: "energy"},
		"Narrow":  {Kind: "ai", Name: "grid-storage"},
		"Grouped": {Kind: "topic", Name: "Energy news"},
	}
	for _, filter := range []string{"unread", "all"} {
		page := mustStream(t, svc, model.StreamQuery{Scope: "all", Filter: filter, Tag: "energy"})
		if len(page.Items) != len(want) {
			t.Fatalf("%s: %d stories, want %d", filter, len(page.Items), len(want))
		}
		for _, item := range page.Items {
			if item.TagMatch == nil || *item.TagMatch != want[item.Headline] {
				t.Errorf("%s: %s matched by %+v, want %+v", filter, item.Headline, item.TagMatch, want[item.Headline])
			}
		}
	}
	// The old name of a tag finds and explains the same story.
	page := mustStream(t, svc, model.StreamQuery{Scope: "all", Tag: "grid-batteries"})
	if item := streamItem(t, page, "article", narrow); item.TagMatch == nil || item.TagMatch.Name != "grid-storage" {
		t.Errorf("old name matched by %+v", item.TagMatch)
	}

	off := pinnedViewFeatures
	off.PinnedViews = false
	for _, tc := range []struct {
		svc *service.StreamService
		tag string
	}{{svc, ""}, {service.NewStreamService(d).WithFeatures(off), "energy"}} {
		page, err := tc.svc.GetStream(ctx, model.StreamQuery{Scope: "all", Tag: tc.tag})
		if err != nil || slices.ContainsFunc(page.Items, func(i model.StreamItem) bool { return i.TagMatch != nil }) {
			t.Errorf("tag %q: unexpected reason, or error %v", tc.tag, err)
		}
	}
}
