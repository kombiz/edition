package service_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/obra/edition/internal/config"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

var personalTagFeatures = config.Features{AITags: true, TagTaxonomy: true, SubjectFollows: true, PersonalTags: true}

func setTag(t *testing.T, svc *service.StreamService, kind string, id int64, tag string, on bool, want ...string) {
	t.Helper()
	got, err := svc.SetPersonalTag(context.Background(), kind, id, tag, on)
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("SetPersonalTag(%s:%d, %q, %v) = %v, %v, want %v", kind, id, tag, on, got, err, want)
	}
}

func taggedIDs(t *testing.T, svc *service.StreamService, scope, tag string) []string {
	t.Helper()
	var got []string
	for _, item := range mustStream(t, svc, model.StreamQuery{Scope: scope, Filter: "all", Sort: "chrono", Tag: tag}).Items {
		got = append(got, item.Kind+":"+item.Headline)
	}
	slices.Sort(got)
	return got
}

func TestPersonalTagsOnStories(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewStreamService(d).WithFeatures(personalTagFeatures)
	now := time.Now().UTC()
	savedAt := now
	feed := seedFeed(t, d, "Harbor Ledger")
	one := seedArticle(t, d, feed, articleSpec{Title: "One", PublishedAt: now, IsSaved: true, SavedAt: &savedAt})
	two := seedArticle(t, d, feed, articleSpec{Title: "Two", PublishedAt: now})
	alone := seedArticle(t, d, feed, articleSpec{Title: "Alone", PublishedAt: now})
	seedArticle(t, d, feed, articleSpec{Title: "Untagged", PublishedAt: now})
	clip := seedSavedArticle(t, d, loadManualFeedID(t, d), "Clip", now, false, true, &savedAt, `{}`, "ok", "")
	cluster := seedCluster(t, d, "Group", now, one, two)
	execSeed(t, d, `INSERT INTO story_ai_enrichment (kind, target_id, ai_tags_json) VALUES ('article', ?, '["ferries","energy"]')`, alone)

	setTag(t, svc, "cluster", cluster, "Boat Trip!", true, "boat-trip")
	setTag(t, svc, "cluster", cluster, "boat-trip", true, "boat-trip") // adding twice changes nothing
	setTag(t, svc, "article", alone, "energy", true, "energy")
	setTag(t, svc, "article", clip, "boat-trip", true, "boat-trip")
	setTag(t, svc, "article", clip, "aaa", true, "aaa", "boat-trip")

	// A tag on a grouped story reaches the story and each of its articles. A
	// page the reader clipped shows up too, though All leaves clips out.
	if got := taggedIDs(t, svc, "all", "boat-trip"); !slices.Equal(got, []string{"article:Clip", "cluster:Group"}) {
		t.Errorf("all = %v", got)
	}
	if got := taggedIDs(t, svc, "saved", "boat-trip"); !slices.Equal(got, []string{"article:Clip", "article:One"}) {
		t.Errorf("saved = %v", got)
	}
	if got := taggedIDs(t, svc, "all", ""); slices.Contains(got, "article:Clip") {
		t.Errorf("a tagged clip joined All: %v", got)
	}

	// The reader's tags stay apart from the AI's, with no repeats.
	article, err := svc.GetArticle(ctx, alone)
	if err != nil || !slices.Equal(article.MyTags, []string{"energy"}) || !slices.Equal(article.AITags, []string{"ferries"}) {
		t.Errorf("article tags = %v and %v, %v", article.MyTags, article.AITags, err)
	}
	page := mustStream(t, svc, model.StreamQuery{Scope: "all", Filter: "all"})
	if item := streamItem(t, page, "cluster", cluster); !slices.Equal(item.MyTags, []string{"boat-trip"}) {
		t.Errorf("cluster tags = %v", item.MyTags)
	}

	list, err := svc.ListPersonalTags(ctx)
	if err != nil || !reflect.DeepEqual(list.Mine, []service.PersonalTag{{Tag: "aaa", Count: 1}, {Tag: "boat-trip", Count: 2}, {Tag: "energy", Count: 1}}) ||
		!slices.Contains(list.Suggestions, "ferries") {
		t.Errorf("list = %+v, %v", list, err)
	}

	// Regrouping keeps the tag. Removing it from the story removes it everywhere.
	execSeed(t, d, `DELETE FROM story_clusters WHERE id = ?`, cluster)
	regrouped := seedCluster(t, d, "Regrouped", now, two, alone)
	if got := taggedIDs(t, svc, "all", "boat-trip"); !slices.Equal(got, []string{"article:Clip", "article:One", "cluster:Regrouped"}) {
		t.Errorf("after regrouping = %v", got)
	}
	setTag(t, svc, "cluster", regrouped, "boat-trip", false, "energy")
	setTag(t, svc, "cluster", regrouped, "energy", false)
	if got := taggedIDs(t, svc, "all", "energy"); !slices.Equal(got, nil) {
		t.Errorf("the AI tag of one member article marked the whole story: %v", got)
	}

	for _, tc := range []struct {
		kind, tag string
		id        int64
		want      error
	}{
		{"article", "x", 999, service.ErrInvalidInput}, {"article", "https://a.example", one, service.ErrInvalidInput},
		{"topic", "boats", one, service.ErrInvalidInput}, {"article", "boats", 999, service.ErrNotFound}, {"cluster", "boats", 999, service.ErrNotFound},
	} {
		if _, err := svc.SetPersonalTag(ctx, tc.kind, tc.id, tc.tag, true); !errors.Is(err, tc.want) {
			t.Errorf("SetPersonalTag(%s:%d, %q) = %v, want %v", tc.kind, tc.id, tc.tag, err, tc.want)
		}
	}
}

// Renaming a tag in tag review renames the reader's tags as well.
func TestPersonalTagsFollowTagRules(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewStreamService(d).WithFeatures(personalTagFeatures)
	now := time.Now().UTC()
	id := seedArticle(t, d, seedFeed(t, d, "Harbor Ledger"), articleSpec{Title: "One", PublishedAt: now})
	setTag(t, svc, "article", id, "ferrys", true, "ferrys")
	setTag(t, svc, "article", id, "ferries", true, "ferries", "ferrys")
	for _, rule := range []service.TagRule{{Slug: "ferrys", AliasOf: "ferries"}, {Slug: "ferries", ParentSlug: "transport"}} {
		if err := svc.SaveTagRule(ctx, rule); err != nil {
			t.Fatal(err)
		}
	}
	for _, tag := range []string{"ferries", "ferrys", "transport"} {
		if got := taggedIDs(t, svc, "all", tag); !slices.Equal(got, []string{"article:One"}) {
			t.Errorf("tag %q = %v", tag, got)
		}
	}
	if list, err := svc.ListPersonalTags(ctx); err != nil || !reflect.DeepEqual(list.Mine, []service.PersonalTag{{Tag: "ferries", Count: 1}}) {
		t.Errorf("list = %+v, %v", list, err)
	}
	setTag(t, svc, "article", id, "ferries", false) // both spellings go
	setTag(t, svc, "article", id, "ferrys", true, "ferries")
}

// A followed tag brings in stories the reader tagged, copies and exports carry
// the tag, and cleanup leaves a tagged article alone.
func TestPersonalTagsReachFollowsCopiesAndCleanup(t *testing.T) {
	ctx := context.Background()
	for _, taxonomy := range []bool{true, false} {
		d := db.NewTestDB(t)
		features := personalTagFeatures
		features.TagTaxonomy = taxonomy
		features.TrackedUpdates, features.FollowedUpdates = true, true
		svc := service.NewStreamService(d).WithFeatures(features)
		now := time.Now().UTC()
		feed := seedFeed(t, d, "Harbor Ledger")
		if err := svc.SetSubjectFollow(ctx, "tag", "boats", true); err != nil {
			t.Fatal(err)
		}
		fresh := seedArticle(t, d, feed, articleSpec{Title: "Fresh", PublishedAt: now.Add(time.Minute)})
		setTag(t, svc, "article", fresh, "boats", true, "boats")
		page := mustStream(t, svc, model.StreamQuery{Scope: "tracked", Filter: "updates"})
		if len(page.Items) != 1 || !slices.Equal(page.Items[0].FollowedSubjects, []string{"boats"}) {
			t.Errorf("taxonomy %v: followed = %+v", taxonomy, page.Items)
		}

		copied, _, err := service.NewStoryCopyService(d, features).Save(ctx, "article", fresh)
		if err != nil || !slices.Equal(copied.Tags, []string{"boats"}) {
			t.Errorf("copy tags = %v, %v", copied, err)
		}
		bundle, err := service.NewArchiveService(d, service.ArchiveConfig{Features: features}).BuildMarkdown(ctx, "article", fresh)
		if err != nil || !slices.Contains(bundle.Tags, "boats") {
			t.Errorf("export tags = %v, %v", bundle, err)
		}

		old := now.Add(-400 * 24 * time.Hour)
		kept := seedArticle(t, d, feed, articleSpec{Title: "Kept", PublishedAt: old, IsRead: true})
		seedArticle(t, d, feed, articleSpec{Title: "Gone", PublishedAt: old, IsRead: true})
		setTag(t, svc, "article", kept, "boats", true, "boats")
		for _, dry := range []bool{true, false} {
			res, err := service.NewRetentionService(d).Prune(ctx, service.PruneOptions{ArticleDays: 30, DryRun: dry})
			if err != nil || res.ArticlesDeleted != 1 {
				t.Errorf("prune (dry %v) = %+v, %v, want one article", dry, res, err)
			}
		}
		if _, err := svc.GetArticle(ctx, kept); err != nil {
			t.Errorf("cleanup removed a tagged article: %v", err)
		}
	}
}

// With AI tags off no tags show anywhere. With tag rules off, suggestions use
// the names as they are.
func TestPersonalTagsRespectFeatures(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	id := seedArticle(t, d, seedFeed(t, d, "Harbor Ledger"), articleSpec{Title: "One", PublishedAt: time.Now().UTC()})
	plain := service.NewStreamService(d).WithFeatures(config.Features{AITags: true, PersonalTags: true})
	setTag(t, plain, "article", id, "ai-safety-lawsuits", true, "ai-safety-lawsuits") // seeded as another tag's old name
	if list, err := plain.ListPersonalTags(ctx); err != nil || !slices.Equal(list.Suggestions, []string{"ai-safety-lawsuits"}) {
		t.Errorf("suggestions without tag rules = %+v, %v", list, err)
	}

	headlines := service.NewStreamService(d).WithFeatures(config.Features{AIHeadlines: true})
	item := streamItem(t, mustStream(t, headlines, model.StreamQuery{Scope: "all", Filter: "all"}), "article", id)
	article, err := headlines.GetArticle(ctx, id)
	if err != nil || len(item.MyTags) != 0 || len(article.MyTags) != 0 {
		t.Errorf("tags shown with AI tags off: %v and %v, %v", item.MyTags, article.MyTags, err)
	}
}
