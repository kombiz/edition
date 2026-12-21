package service_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/obra/edition/internal/config"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

// A page is a continuation of the reader's original scan. A read on the first
// page must not remove still-unseen articles from the next page.
func TestUnreadScanAfterRead(t *testing.T) {
	for _, tc := range []struct {
		scope, sort    string
		pageSize, read int
	}{
		{"all", "chrono", 50, 0},
		{"all", "chrono", 50, 5},
		{"all", "ranked", 4, 1},
		{"feed", "chrono", 4, 4},
	} {
		name := fmt.Sprintf("%s-%s-page%d-read%d", tc.scope, tc.sort, tc.pageSize, tc.read)
		t.Run(name, func(t *testing.T) {
			d := db.NewTestDB(t)
			feed := seedFeed(t, d, "Unread scan")
			stream := service.NewStreamService(d)
			changes := service.NewMutationService(d, nil)
			now := time.Now().UTC()
			var want []int64
			for i := 1; i <= 3*tc.pageSize; i++ {
				id := seedArticle(t, d, feed, articleSpec{
					Title:       fmt.Sprintf("Report %03d", i),
					PublishedAt: now.Add(-time.Duration(i) * time.Hour),
				})
				want = append(want, id)
			}
			q := model.StreamQuery{Scope: tc.scope, Filter: "unread", Sort: tc.sort, Limit: tc.pageSize}
			if tc.scope == "feed" {
				q.ScopeID = feed
			}
			page := mustStream(t, stream, q)
			requireItemIDs(t, page, want[:tc.pageSize])
			got := pageItemIDs(page)
			for _, id := range got[:tc.read] {
				if err := changes.SetArticleRead(t.Context(), id, true); err != nil {
					t.Fatal(err)
				}
			}
			for count := 1; page.HasMore; count++ {
				if count > len(want) || page.NextCursor == "" || q.Cursor == page.NextCursor {
					t.Fatal("cursor did not advance")
				}
				q.Cursor = page.NextCursor
				page = mustStream(t, stream, q)
				got = append(got, pageItemIDs(page)...)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("got %d of %d items, first continuation = %v, want %d", len(got), len(want), got[tc.pageSize:min(tc.pageSize+5, len(got))], want[tc.pageSize])
			}
			q.Cursor, q.Limit = "", len(want)
			requireItemIDs(t, mustStream(t, stream, q), want[tc.read:])
		})
	}
}

func TestUnreadScanKeepsRankUntilRefresh(t *testing.T) {
	d := db.NewTestDB(t)
	feed := seedFeed(t, d, "Changing rank")
	svc := service.NewStreamService(d)
	now := time.Now().UTC()
	var ids []int64
	for i := 0; i < 10; i++ {
		ids = append(ids, seedArticle(t, d, feed, articleSpec{Title: fmt.Sprintf("Report %d", i), PublishedAt: now.Add(-time.Duration(i+1) * time.Hour)}))
	}
	q := model.StreamQuery{Scope: "all", Limit: 4}
	first := mustStream(t, svc, q)
	requireItemIDs(t, first, ids[:4])
	q.Cursor = first.NextCursor
	setArticleScore(t, d, ids[7], 1, false)
	setArticleScore(t, d, ids[0], -1, true)
	newID := seedArticle(t, d, feed, articleSpec{Title: "Breaking", PublishedAt: now})
	seedArticle(t, d, feed, articleSpec{Title: "Backdated", PublishedAt: now.Add(-6 * time.Hour)})
	// Another device can read an item we have not reached, too.
	if err := service.NewMutationService(d, nil).SetArticleRead(t.Context(), ids[5], true); err != nil {
		t.Fatal(err)
	}
	second := mustStream(t, svc, q)
	requireItemIDs(t, second, []int64{ids[4], ids[6], ids[7], ids[8]})
	requireItemIDs(t, mustStream(t, svc, q), pageItemIDs(second))
	q.Cursor = second.NextCursor
	last := mustStream(t, svc, q)
	requireItemIDs(t, last, ids[9:])
	if last.HasMore || last.NextCursor != "" {
		t.Fatal("unexpected continuation")
	}
	q.Cursor, q.Limit = "", 2
	requireItemIDs(t, mustStream(t, svc, q), []int64{ids[7], newID})
}

func TestUnreadScanGroupAndTies(t *testing.T) {
	d := db.NewTestDB(t)
	feed := seedFeed(t, d, "Grouped")
	now := time.Now().UTC()
	add := func(title string, at time.Time) int64 {
		return seedArticle(t, d, feed, articleSpec{Title: title, PublishedAt: at})
	}
	single := add("Single", now)
	a, b := add("First", now), add("Second", now)
	group := seedCluster(t, d, "Both reports", now, a, b)
	last := add("Last", now.Add(-time.Hour))
	svc := service.NewStreamService(d)
	mut := service.NewMutationService(d, nil)
	q := model.StreamQuery{Scope: "all", Sort: "chrono", Limit: 1}
	first := mustStream(t, svc, q)
	streamItem(t, first, "article", single)
	q.Cursor = first.NextCursor
	if err := mut.SetArticleRead(t.Context(), a, true); err != nil {
		t.Fatal(err)
	}
	// A newer source can move the cluster ahead of page one.
	execSeed(t, d, "UPDATE story_clusters SET last_published_at = ? WHERE id = ?", db.FormatTime(now.Add(time.Hour)), group)
	second := mustStream(t, svc, q)
	item := streamItem(t, second, "cluster", group)
	if item.IsRead || len(item.Articles) != 2 {
		t.Fatalf("partial group = %+v", item)
	}
	if _, err := mut.SetClusterRead(t.Context(), group, true); err != nil {
		t.Fatal(err)
	}
	q.Cursor = second.NextCursor
	requireItemIDs(t, mustStream(t, svc, q), []int64{last})
	// Retrying from before the now-read group should fill from the next row.
	q.Cursor = first.NextCursor
	requireItemIDs(t, mustStream(t, svc, q), []int64{last})
}

func TestUnreadScanBoundToQuery(t *testing.T) {
	d := db.NewTestDB(t)
	feed := seedFeed(t, d, "Bound")
	now := time.Now().UTC()
	var ids []int64
	for _, title := range []string{"One", "Two", "Three"} {
		ids = append(ids, seedArticle(t, d, feed, articleSpec{Title: title, PublishedAt: now}))
	}
	svc := service.NewStreamService(d).WithFeatures(config.Features{AITags: true})
	q := model.StreamQuery{Scope: "feed", ScopeID: feed, Sort: "chrono", Limit: 1}
	q.Cursor = mustStream(t, svc, q).NextCursor
	if q.Cursor == "" {
		t.Fatal("no cursor")
	}
	for _, change := range []func(*model.StreamQuery){
		func(q *model.StreamQuery) { q.Scope = "all" },
		func(q *model.StreamQuery) { q.ScopeID++ },
		func(q *model.StreamQuery) { q.Sort = "ranked" },
		func(q *model.StreamQuery) { q.Filter = "all" },
		func(q *model.StreamQuery) { q.Tag = "new" },
		func(q *model.StreamQuery) { q.Query = "different" },
		func(q *model.StreamQuery) { q.Cursor = "NQ" }, // pre-upgrade offset
	} {
		other := q
		change(&other)
		if _, err := svc.GetStream(t.Context(), other); !errors.Is(err, service.ErrInvalidInput) {
			t.Fatalf("query %+v returned %v", other, err)
		}
	}
	// Two tabs can resume the same position without advancing each other.
	t.Run("concurrent retries", func(t *testing.T) {
		for range 2 {
			t.Run("tab", func(t *testing.T) {
				t.Parallel()
				next := mustStream(t, svc, q)
				requireItemIDs(t, next, ids[1:2])
				last := q
				last.Cursor = next.NextCursor
				requireItemIDs(t, mustStream(t, svc, last), ids[2:])
			})
		}
	})
	q.Limit = 2
	if page := mustStream(t, svc, q); len(page.Items) != 2 || page.HasMore {
		t.Fatal("page size change lost items")
	}
	if _, err := service.NewStreamService(d).GetStream(t.Context(), q); !errors.Is(err, service.ErrStreamCursor) {
		t.Fatalf("restart returned %v", err)
	}
}

func TestUnreadScanPastCandidateWindow(t *testing.T) {
	d := db.NewTestDB(t)
	feed := seedFeed(t, d, "Long feed")
	now := time.Now().UTC()
	const count = 2005
	execSeed(t, d, `WITH RECURSIVE numbers(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM numbers WHERE i < ?)
		INSERT INTO articles(feed_id,guid,url,title,published_at)
		SELECT ?, 'item-' || i, 'https://example.com/' || i, 'Item ' || i, ? FROM numbers`, count, feed, db.FormatTime(now))
	svc := service.NewStreamService(d)
	for _, order := range []string{"chrono", "ranked"} {
		t.Run(order, func(t *testing.T) {
			q := model.StreamQuery{Scope: "all", Sort: order, Limit: 199}
			got := 0
			for {
				page := mustStream(t, svc, q)
				for _, item := range page.Items {
					got++
					if item.ID != int64(got) {
						t.Fatalf("item %d = %d", got, item.ID)
					}
				}
				if !page.HasMore {
					break
				}
				if page.NextCursor == "" || len(page.Items) != q.Limit {
					t.Fatalf("incomplete page after %d rows", got)
				}
				q.Cursor = page.NextCursor
			}
			if got != count {
				t.Fatalf("got %d items, want %d", got, count)
			}
		})
	}
}

func TestUnreadScanSavedOrder(t *testing.T) {
	d := db.NewTestDB(t)
	feed := seedFeed(t, d, "Reading list")
	svc := service.NewStreamService(d)
	now := time.Now().UTC()
	add := func(title string, saved *time.Time) int64 {
		return seedArticle(t, d, feed, articleSpec{Title: title, PublishedAt: now, IsSaved: true, SavedAt: saved})
	}
	first, second := add("First", &now), add("Second", &now)
	legacy := add("No save date", nil)
	q := model.StreamQuery{Scope: "saved", Filter: "unread", Limit: 1}
	page := mustStream(t, svc, q)
	requireItemIDs(t, page, []int64{second})
	if err := service.NewMutationService(d, nil).SetArticleRead(t.Context(), second, true); err != nil {
		t.Fatal(err)
	}
	q.Cursor, q.Limit = page.NextCursor, 2
	requireItemIDs(t, mustStream(t, svc, q), []int64{first, legacy})
}
