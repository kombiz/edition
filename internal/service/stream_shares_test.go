package service_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

func seedSocialAccount(t *testing.T, d *db.DB, handle string, followed, muted bool) int64 {
	t.Helper()
	f, m := 0, 0
	if followed {
		f = 1
	}
	if muted {
		m = 1
	}
	return insertID(t, d,
		`INSERT INTO social_accounts (platform, remote_id, handle, display_name, is_followed, muted) VALUES ('bluesky', ?, ?, ?, ?, ?) RETURNING id`,
		"did:plc:"+handle, handle, handle, f, m)
}

func seedSocialShare(t *testing.T, d *db.DB, authorID, articleID int64, remoteID string, postedAt time.Time) {
	t.Helper()
	postID := insertID(t, d,
		`INSERT INTO social_posts (platform, remote_id, author_id, post_url, text, posted_at) VALUES ('bluesky', ?, ?, ?, 'shared link', ?) RETURNING id`,
		remoteID, authorID, "https://bsky.app/post/"+remoteID, db.FormatTime(postedAt))
	execSeed(t, d,
		`INSERT INTO social_post_attachments (social_post_id, article_id, canonical_url, match_kind) VALUES (?, ?, 'https://example.com', 'link')`,
		postID, articleID)
}

func TestStreamSocialMostSharedWindowed(t *testing.T) {
	d := db.NewTestDB(t)
	ctx := context.Background()
	svc := service.NewStreamService(d)
	now := time.Now().UTC()

	var socialFeedID int64
	if err := d.QueryRow(ctx, `SELECT id FROM feeds WHERE kind = 'social' LIMIT 1`).Scan(&socialFeedID); err != nil {
		t.Fatalf("find social feed: %v", err)
	}

	// Article published 2 days ago, but shared by 3 followed accounts in last 2 hours.
	viralOld := insertID(t, d,
		`INSERT INTO articles (feed_id, guid, url, title, published_at) VALUES (?, 'g1', 'https://example.com/viral', 'Viral Old Story', ?) RETURNING id`,
		socialFeedID, db.FormatTime(now.Add(-48*time.Hour)))
	// Article shared by 1 followed account in last hour + 1 muted account.
	singleRecent := insertID(t, d,
		`INSERT INTO articles (feed_id, guid, url, title, published_at) VALUES (?, 'g2', 'https://example.com/single', 'Single Share Story', ?) RETURNING id`,
		socialFeedID, db.FormatTime(now.Add(-30*time.Minute)))
	// Article shared by 2 followed accounts 10 hours ago (outside 6h, inside 24h).
	tenHoursAgo := insertID(t, d,
		`INSERT INTO articles (feed_id, guid, url, title, published_at) VALUES (?, 'g3', 'https://example.com/10h', 'Ten Hours Ago Story', ?) RETURNING id`,
		socialFeedID, db.FormatTime(now.Add(-11*time.Hour)))

	a1 := seedSocialAccount(t, d, "alice.bsky.social", true, false)
	a2 := seedSocialAccount(t, d, "bob.bsky.social", true, false)
	a3 := seedSocialAccount(t, d, "carol.bsky.social", true, false)
	muted := seedSocialAccount(t, d, "noisy.bsky.social", true, true)

	for i, aid := range []int64{a1, a2, a3} {
		seedSocialShare(t, d, aid, viralOld, fmt.Sprintf("viral-%d", i), now.Add(-2*time.Hour))
	}
	seedSocialShare(t, d, a1, singleRecent, "single-1", now.Add(-20*time.Minute))
	seedSocialShare(t, d, muted, singleRecent, "single-muted", now.Add(-15*time.Minute))

	seedSocialShare(t, d, a1, tenHoursAgo, "old-1", now.Add(-10*time.Hour))
	seedSocialShare(t, d, a2, tenHoursAgo, "old-2", now.Add(-10*time.Hour))

	// 6h window: viralOld (3) then singleRecent (1); tenHoursAgo excluded.
	page6h, err := svc.GetStream(ctx, model.StreamQuery{
		Scope:  "social",
		Sort:   "shares",
		Window: "6h",
		Filter: "unread",
	})
	if err != nil {
		t.Fatalf("GetStream 6h: %v", err)
	}
	requireItemIDs(t, page6h, []int64{viralOld, singleRecent})
	if page6h.Items[0].ShareCount != 3 || page6h.Items[1].ShareCount != 1 {
		t.Fatalf("6h share counts = [%d, %d], want [3, 1]", page6h.Items[0].ShareCount, page6h.Items[1].ShareCount)
	}

	// 24h window: viralOld (3), tenHoursAgo (2), singleRecent (1).
	page24h, err := svc.GetStream(ctx, model.StreamQuery{
		Scope:  "social",
		Sort:   "shares",
		Window: "24h",
		Filter: "unread",
	})
	if err != nil {
		t.Fatalf("GetStream 24h: %v", err)
	}
	requireItemIDs(t, page24h, []int64{viralOld, tenHoursAgo, singleRecent})
	if page24h.Items[1].ShareCount != 2 {
		t.Fatalf("24h tenHoursAgo ShareCount = %d, want 2", page24h.Items[1].ShareCount)
	}

	// A new share can reorder the live ranking. Keep the scan order while
	// displaying the current counts, even after the first item is read.
	q := model.StreamQuery{Scope: "social", Sort: "shares", Window: "24h", Limit: 1}
	first := mustStream(t, svc, q)
	requireItemIDs(t, first, []int64{viralOld})
	if err := service.NewMutationService(d, nil).SetArticleRead(ctx, viralOld, true); err != nil {
		t.Fatal(err)
	}
	seedSocialShare(t, d, a2, singleRecent, "single-2", now)
	q.Cursor, q.Limit = first.NextCursor, 2
	next := mustStream(t, svc, q)
	requireItemIDs(t, next, []int64{tenHoursAgo, singleRecent})
	if next.Items[1].ShareCount != 2 || next.HasMore {
		t.Fatalf("stale share count or unexpected continuation")
	}
	q.Cursor = ""
	requireItemIDs(t, mustStream(t, svc, q), []int64{singleRecent, tenHoursAgo})

	// Reject sort=shares outside social scope or invalid window.
	if _, err := svc.GetStream(ctx, model.StreamQuery{Scope: "all", Sort: "shares"}); !errors.Is(err, service.ErrInvalidInput) {
		t.Fatalf("all + shares err = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.GetStream(ctx, model.StreamQuery{Scope: "social", Sort: "shares", Window: "12h"}); !errors.Is(err, service.ErrInvalidInput) {
		t.Fatalf("invalid window err = %v, want ErrInvalidInput", err)
	}
}
