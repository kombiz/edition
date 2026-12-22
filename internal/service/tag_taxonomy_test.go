package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/obra/edition/internal/config"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/jobs"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

func TestTagTaxonomyResolvesExistingTagsAndFollows(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	flags := config.Features{AITags: true, TagTaxonomy: true, SubjectFollows: true, TrackedUpdates: true, FollowedUpdates: true}
	svc := service.NewStreamService(d).WithFeatures(flags)
	feed := seedFeed(t, d, "Legal News")
	now := time.Now().UTC()
	article := seedArticle(t, d, feed, articleSpec{Title: "AI safety lawsuits grow", PublishedAt: now.Add(-time.Hour)})
	execSeed(t, d, `INSERT INTO story_ai_enrichment (kind, target_id, ai_tags_json) VALUES ('article', ?, '["ai-safety-lawsuits","ai-safety-lawsuit","high-risk-ai"]')`, article)
	topic := seedTopic(t, d, "ai-safety", "AI Safety")
	if err := svc.SetSubjectFollow(ctx, "topic", strconv.FormatInt(topic, 10), true); err != nil {
		t.Fatal(err)
	}
	execSeed(t, d, `INSERT INTO subject_follows (tag, followed_at) VALUES ('ai-safety-lawsuits', ?)`, db.FormatTime(now.Add(-2*time.Hour)))
	execSeed(t, d, `UPDATE subject_follows SET followed_at = ? WHERE topic_id = ?`, db.FormatTime(now.Add(-2*time.Hour)), topic)

	for _, tag := range []string{"ai-safety", "ai-safety-lawsuits", "ai-safety-lawsuit"} {
		page := mustStream(t, svc, model.StreamQuery{Scope: "all", Tag: tag})
		item := streamItem(t, page, "article", article)
		if !slices.Equal(item.AITags, []string{"ai-safety-lawsuit", "high-risk-ai"}) {
			t.Fatalf("tag %q displayed %v", tag, item.AITags)
		}
	}

	follows, err := svc.ListSubjectFollows(ctx)
	if err != nil || !slices.Equal(follows.Tags, []string{"ai-safety-lawsuit"}) {
		t.Fatalf("canonical follows: %+v, %v", follows, err)
	}
	if err := svc.SetSubjectFollow(ctx, "tag", "ai-safety-lawsuit", true); err != nil {
		t.Fatal(err)
	}
	query := model.StreamQuery{Scope: "tracked", Filter: "updates"}
	item := streamItem(t, mustStream(t, svc, query), "article", article)
	if !slices.Equal(item.FollowedSubjects, []string{"AI Safety", "ai-safety-lawsuit"}) {
		t.Fatalf("wrong matched follows: %v", item.FollowedSubjects)
	}
	if err := svc.SetSubjectFollow(ctx, "tag", "ai-safety-lawsuit", false); err != nil {
		t.Fatal(err)
	}
	item = streamItem(t, mustStream(t, svc, query), "article", article)
	if !slices.Equal(item.FollowedSubjects, []string{"AI Safety"}) {
		t.Fatalf("unfollow did not remove legacy alias: %v", item.FollowedSubjects)
	}
	disabled := service.NewStreamService(d).WithFeatures(config.Features{AITags: true})
	if page := mustStream(t, disabled, model.StreamQuery{Scope: "all", Tag: "ai-safety"}); len(page.Items) != 0 {
		t.Fatalf("taxonomy changed disabled filter: %+v", page.Items)
	}
}

func TestTagReviewRecordsDecisionsAndWeeklyCompletion(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewStreamService(d)
	seedTopic(t, d, "grid-storage", "Grid storage")
	review, err := svc.GetTagReview(ctx)
	if err != nil || !review.Due || !slices.Contains(review.Candidates, "grid-storage") {
		t.Fatalf("initial review = %+v, %v", review, err)
	}
	if err := svc.SaveTagRule(ctx, service.TagRule{Slug: "AI safety", AliasOf: "AI safety lawsuits"}); !errors.Is(err, service.ErrConflict) {
		t.Fatalf("mixed ancestry cycle returned %v", err)
	}
	if err := svc.SaveTagRule(ctx, service.TagRule{Slug: "Grid Storage", ParentSlug: "Energy"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.FinishTagReview(ctx); err != nil {
		t.Fatal(err)
	}
	review, err = svc.GetTagReview(ctx)
	if err != nil || review.Due || review.LastReview == nil || slices.Contains(review.Candidates, "grid-storage") ||
		!slices.Contains(review.Rules, service.TagRule{Slug: "grid-storage", ParentSlug: "energy"}) {
		t.Fatalf("completed review = %+v, %v", review, err)
	}
}

type taxonomyGenerator struct {
	t *testing.T
}

func (g taxonomyGenerator) GenerateJSON(_ context.Context, _, prompt, _ string, out any) error {
	if !strings.Contains(prompt, "Existing tags: ai-safety") {
		g.t.Fatalf("missing relevant vocabulary: %s", prompt)
	}
	return json.Unmarshal([]byte(`{"tags":["ai-safety-lawsuits","novel-oversight"]}`), out)
}

func TestTagTaxonomyStandardizesNewEnrichment(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	feed := seedFeed(t, d, "Policy News")
	article := seedArticle(t, d, feed, articleSpec{Title: "AI safety in court", PublishedAt: time.Now()})
	flags := config.Features{AITags: true, TagTaxonomy: true}
	queue := jobs.NewQueue(d)
	enrichment := service.NewEnrichmentService(d, queue, taxonomyGenerator{t}, service.NewPromptService(d).WithFeatures(flags), "test", flags)
	queue.Register(service.JobKindEnrichStory, enrichment.RunJob)
	if err := enrichment.Enqueue(ctx, "article", article, false); err != nil {
		t.Fatal(err)
	}
	if worked, err := queue.RunOnce(ctx); !worked || err != nil {
		t.Fatalf("queue run = %v, %v", worked, err)
	}
	var stored string
	if err := d.QueryRow(ctx, `SELECT ai_tags_json FROM story_ai_enrichment WHERE kind = 'article' AND target_id = ?`, article).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != `["ai-safety-lawsuit","novel-oversight"]` {
		t.Fatalf("unexpected persisted tags: %s", stored)
	}
}
