package service_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/obra/edition/internal/config"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

func TestSubjectFollowsDeduplicateUpdates(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	now := time.Now().UTC()
	svc := service.NewStreamService(d).WithFeatures(config.Features{
		TrackedUpdates: true, FollowedUpdates: true, SubjectFollows: true, AITags: true,
	}).WithEnricher(service.NewArchiveService(d, service.ArchiveConfig{}))
	feed := seedFeed(t, d, "Grid news")
	topic := seedTopic(t, d, "storage", "Storage")
	topicKey := strconv.FormatInt(topic, 10)
	for _, subject := range [][2]string{{"topic", topicKey}, {"tag", "réseau-électrique"}} {
		if err := svc.SetSubjectFollow(ctx, subject[0], subject[1], true); err != nil {
			t.Fatal(err)
		}
	}
	follows, err := svc.ListSubjectFollows(ctx)
	if err != nil || !slices.Equal(follows.Topics, []int64{topic}) || !slices.Equal(follows.Tags, []string{"réseau-électrique"}) {
		t.Fatalf("unexpected follows: %+v, %v", follows, err)
	}
	if err := svc.SetSubjectFollow(ctx, "topic", "999999", true); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("missing topic returned %v", err)
	}

	baseline := now.Add(-2 * time.Hour)
	execSeed(t, d, `UPDATE subject_follows SET followed_at = ?`, db.FormatTime(baseline))
	if err := svc.SetSubjectFollow(ctx, "topic", topicKey, true); err != nil {
		t.Fatal(err)
	}

	published := now.Add(-time.Hour)
	member := seedArticle(t, d, feed, articleSpec{Title: "Grid pilot", PublishedAt: published})
	old := seedArticle(t, d, feed, articleSpec{Title: "Old report", PublishedAt: baseline.Add(-time.Hour)})
	read := seedArticle(t, d, feed, articleSpec{Title: "Already read", PublishedAt: published, IsRead: true})
	for _, article := range []int64{member, old, read} {
		execSeed(t, d, `INSERT INTO article_topics (article_id, topic_id, confidence) VALUES (?, ?, 1)`, article, topic)
	}
	cluster := seedCluster(t, d, "Grid story", published, member)
	execSeed(t, d, `INSERT INTO story_ai_enrichment (kind, target_id, ai_tags_json) VALUES ('cluster', ?, '["réseau-électrique"]')`, cluster)
	query := model.StreamQuery{Scope: "tracked", Filter: "updates"}
	page := mustStream(t, svc, query)
	if len(page.Items) != 1 {
		t.Fatalf("want one story matching both follows, got %+v", page.Items)
	}
	item := streamItem(t, page, "cluster", cluster)
	if item.IsTracked || item.Updates != nil || !slices.Equal(item.FollowedSubjects, []string{"Storage", "réseau-électrique"}) {
		t.Fatalf("unexpected subject-only story: %+v", item)
	}
	if err := svc.SetSubjectFollow(ctx, "tag", "réseau-électrique", false); err != nil {
		t.Fatal(err)
	}
	item = streamItem(t, mustStream(t, svc, query), "cluster", cluster)
	if !slices.Equal(item.FollowedSubjects, []string{"Storage"}) {
		t.Fatalf("unexpected subjects after unfollow: %+v", item.FollowedSubjects)
	}
	execSeed(t, d, `DELETE FROM topics WHERE id = ?`, topic)
	if page := mustStream(t, svc, query); len(page.Items) != 0 {
		t.Fatalf("deleted topic still contributed stories: %+v", page.Items)
	}
}
