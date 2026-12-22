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

func TestTrackedStoryUpdates(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	baseline := now.Add(-time.Hour)
	firstUpdate := now.Add(-30 * time.Minute)
	feed := seedFeed(t, d, "Tracked updates")
	old := seedArticle(t, d, feed, articleSpec{Title: "Original member", PublishedAt: baseline, IsRead: true})
	newSource := seedArticle(t, d, feed, articleSpec{Title: "New member", PublishedAt: firstUpdate, IsRead: true})
	untracked := seedArticle(t, d, feed, articleSpec{Title: "Untracked standalone", PublishedAt: now})
	cluster := seedCluster(t, d, "Tracked cluster", firstUpdate, old, newSource)
	execSeed(t, d, `UPDATE story_cluster_articles SET added_at = ? WHERE article_id = ?`, db.FormatTime(baseline), old)
	execSeed(t, d, `UPDATE story_cluster_articles SET added_at = ? WHERE article_id = ?`, db.FormatTime(firstUpdate), newSource)
	execSeed(t, d, `INSERT INTO tracked_stories (kind, target_id, created_at) VALUES ('cluster', ?, ?), ('article', ?, ?)`,
		cluster, db.FormatTime(baseline), newSource, db.FormatTime(baseline))

	account := insertID(t, d, `INSERT INTO social_accounts (platform, remote_id, handle, is_followed)
		VALUES ('bluesky', 'active', 'active', 1) RETURNING id`)
	originalAccount := insertID(t, d, `INSERT INTO social_accounts (platform, remote_id, handle, is_followed)
		VALUES ('bluesky', 'original', 'original', 1) RETURNING id`)
	unfollowedAccount := insertID(t, d, `INSERT INTO social_accounts (platform, remote_id, handle)
		VALUES ('bluesky', 'unfollowed', 'unfollowed') RETURNING id`)
	corroboratingAccount := insertID(t, d, `INSERT INTO social_accounts (platform, remote_id, handle, is_followed)
		VALUES ('bluesky', 'corroborating', 'corroborating', 1) RETURNING id`)
	mutedAccount := insertID(t, d, `INSERT INTO social_accounts (platform, remote_id, handle, muted)
		VALUES ('bluesky', 'muted', 'muted', 1) RETURNING id`)
	post := func(name string, accountID int64) int64 {
		return insertID(t, d, `INSERT INTO social_posts (platform, remote_id, author_id, post_url, posted_at)
			VALUES ('bluesky', ?, ?, ?, ?) RETURNING id`, name, accountID, "https://example.com/"+name, db.FormatTime(baseline))
	}
	attach := func(postID int64, articleID, clusterID any, at time.Time, substantive bool) {
		execSeed(t, d, `INSERT INTO social_post_attachments
			(social_post_id, article_id, cluster_id, canonical_url, match_kind, created_at, is_substantive)
			VALUES (?, ?, ?, 'https://example.com/source', 'link', ?, ?)`, postID, articleID, clusterID, db.FormatTime(at), substantive)
	}
	existing := post("existing", originalAccount)
	attach(existing, old, nil, baseline, true)
	attach(existing, nil, cluster, firstUpdate, true)
	newPost := post("new", account)
	attach(newPost, newSource, cluster, firstUpdate, true)
	attach(post("muted", mutedAccount), nil, cluster, firstUpdate, true)
	attach(post("unfollowed", unfollowedAccount), nil, cluster, firstUpdate, true)
	attach(post("corroborating", corroboratingAccount), nil, cluster, firstUpdate, false)

	stream := service.NewStreamService(d).WithSocial(service.NewSocialService(d, nil, nil, false)).WithFeatures(config.Features{StoryArchive: true, TrackedUpdates: true, FollowedUpdates: true}).WithEnricher(service.NewArchiveService(d, service.ArchiveConfig{}))
	getPage := func(s *service.StreamService, query model.StreamQuery) *model.StreamPage {
		t.Helper()
		page, err := s.GetStream(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	tracked := getPage(stream, model.StreamQuery{Scope: "tracked"})
	if len(tracked.Items) != 2 {
		t.Fatalf("tracked stream has %d items, want 2", len(tracked.Items))
	}
	article := streamItem(t, tracked, "article", newSource)
	if !article.IsRead || article.Updates == nil || !slices.Equal(article.Updates.PostIDs, []int64{newPost}) {
		t.Fatalf("tracked article missing discussion update: %+v", article)
	}
	all := model.StreamQuery{Scope: "all", Filter: "all"}
	normal := getPage(stream, all)
	if streamItem(t, normal, "article", untracked).Updates != nil {
		t.Fatal("untracked article has updates")
	}
	for _, page := range []*model.StreamPage{tracked, normal} {
		item := streamItem(t, page, "cluster", cluster)
		updates := item.Updates
		if !item.IsRead || updates == nil || !slices.Equal(updates.ArticleIDs, []int64{newSource}) ||
			!slices.Equal(updates.PostIDs, []int64{newPost}) || !updates.Through.Equal(firstUpdate) {
			t.Fatalf("incorrect updates for read tracked cluster: %+v", updates)
		}
	}

	laterPost := post("later", account)
	attach(laterPost, nil, cluster, now, true)
	execSeed(t, d, `UPDATE social_posts SET like_count = 10 WHERE id = ?`, laterPost)
	onlyUpdates := model.StreamQuery{Scope: "tracked", Filter: "updates", Limit: 1}
	updatesPage := getPage(stream, onlyUpdates)
	if len(updatesPage.Items) != 1 || updatesPage.Items[0].Kind != "cluster" || !updatesPage.HasMore {
		t.Fatalf("most recent update should be first: %+v", updatesPage)
	}
	onlyUpdates.Cursor = updatesPage.NextCursor
	secondPage := getPage(stream, onlyUpdates)
	if len(secondPage.Items) != 1 || secondPage.Items[0].Kind != "article" || secondPage.HasMore {
		t.Fatalf("second updates page should contain the followed article: %+v", secondPage)
	}
	onlyUpdates.Cursor = ""
	archive := service.NewArchiveService(d, service.ArchiveConfig{})
	for _, through := range []time.Time{firstUpdate, firstUpdate, baseline} {
		if err := archive.MarkUpdatesSeen(ctx, "cluster", cluster, through); err != nil {
			t.Fatal(err)
		}
	}
	updates := streamItem(t, getPage(stream, all), "cluster", cluster).Updates
	if updates == nil || len(updates.ArticleIDs) != 0 || !slices.Equal(updates.PostIDs, []int64{laterPost}) {
		t.Fatalf("acknowledgement should leave only the later post: %+v", updates)
	}
	if err := archive.MarkUpdatesSeen(ctx, "cluster", cluster, now); err != nil {
		t.Fatal(err)
	}
	if streamItem(t, getPage(stream, all), "cluster", cluster).Updates != nil {
		t.Fatal("updates remain after acknowledging the later post")
	}
	remaining := getPage(stream, onlyUpdates)
	if len(remaining.Items) != 1 || remaining.Items[0].Kind != "article" || remaining.HasMore {
		t.Fatalf("acknowledged cluster should leave the updates view: %+v", remaining)
	}
	trackingOnly := service.NewStreamService(d).WithFeatures(config.Features{TrackedUpdates: true})
	if _, err := trackingOnly.GetStream(ctx, onlyUpdates); !errors.Is(err, service.ErrInvalidInput) {
		t.Fatalf("updates filter with Front Page feature disabled: %v", err)
	}
	if streamItem(t, getPage(service.NewStreamService(d), all), "cluster", cluster).Updates != nil {
		t.Fatal("flag-off stream contains updates")
	}
	if _, err := service.NewStreamService(d).GetStream(ctx, model.StreamQuery{Scope: "tracked"}); !errors.Is(err, service.ErrInvalidInput) {
		t.Fatalf("flag-off tracked scope: %v", err)
	}
}
