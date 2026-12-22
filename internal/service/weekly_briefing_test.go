package service_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/obra/edition/internal/config"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/service"
)

func TestWeeklyBriefingGroupsReadStoriesByFollowedSubject(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	feed := seedFeed(t, d, "Policy News")
	topic := seedTopic(t, d, "policy", "Policy")
	now := time.Now().UTC()
	execSeed(t, d, `INSERT INTO subject_follows (topic_id, followed_at) VALUES (?, ?)`, topic, db.FormatTime(now.Add(-30*time.Minute)))
	execSeed(t, d, `INSERT INTO subject_follows (tag, followed_at) VALUES ('ai-safety', ?)`, db.FormatTime(now.Add(-30*time.Minute)))

	member := seedArticle(t, d, feed, articleSpec{Title: "Court filing", PublishedAt: now.Add(-48 * time.Hour), IsRead: true})
	cluster := seedCluster(t, d, "AI safety case", now.Add(-48*time.Hour), member)
	execSeed(t, d, `UPDATE story_clusters SET distinct_feed_count = 2 WHERE id = ?`, cluster)
	addArticleTopic(t, d, member, topic, 1)
	execSeed(t, d, `INSERT INTO story_ai_enrichment (kind, target_id, ai_headline, ai_tags_json)
		VALUES ('cluster', ?, 'Court takes up AI safety case', '["ai-safety-lawsuits"]')`, cluster)
	recent := seedArticle(t, d, feed, articleSpec{Title: "New policy", PublishedAt: now.Add(-time.Hour), ContentText: "A policy update.", IsRead: true})
	addArticleTopic(t, d, recent, topic, 1)
	old := seedArticle(t, d, feed, articleSpec{Title: "Older policy", PublishedAt: now.Add(-8 * 24 * time.Hour)})
	addArticleTopic(t, d, old, topic, 1)
	seedArticle(t, d, feed, articleSpec{Title: "Unrelated news", PublishedAt: now.Add(-time.Hour)})

	flags := config.Features{AITags: true, TagTaxonomy: true, AIHeadlines: true}
	svc := service.NewStreamService(d).WithFeatures(flags)
	brief, err := svc.WeeklyBriefing(ctx)
	if err != nil || len(brief.Stories) != 2 {
		t.Fatalf("weekly briefing = %+v, %v", brief, err)
	}
	story := brief.Stories[0]
	if story.Kind != "cluster" || story.ID != cluster ||
		!slices.Equal(story.Subjects, []string{"Policy", "ai-safety"}) ||
		story.Headline != "Court takes up AI safety case" || story.Excerpt != "AI safety case" ||
		story.SourceURL != "https://example.com/articles/court-filing" {
		t.Fatalf("unexpected top story: %+v", story)
	}
	if story := brief.Stories[1]; story.ID != recent || story.Excerpt != "A policy update." {
		t.Fatalf("unexpected read article: %+v", story)
	}
	flags.TagTaxonomy = false
	flags.AIHeadlines = false
	brief, err = svc.WithFeatures(flags).WeeklyBriefing(ctx)
	if err != nil || len(brief.Stories) != 2 ||
		brief.Stories[0].Headline != "AI safety case" ||
		!slices.Equal(brief.Stories[0].Subjects, []string{"Policy"}) {
		t.Fatalf("briefing with taxonomy and AI headlines disabled = %+v, %v", brief, err)
	}
}
