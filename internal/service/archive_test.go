package service_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

func TestArchiveTrackUpdatesDiskAndKarakeepInPlace(t *testing.T) {
	d := db.NewTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()

	feedID := seedFeed(t, d, "Iowa Capital Dispatch")
	articleID := insertID(t, d,
		`INSERT INTO articles (feed_id, guid, url, title, author, extracted_text, published_at) VALUES (?, 'g1', 'https://example.com/iowa', 'Iowa Senate Race Update', 'Jane Reporter', 'Full extracted reporting text here.', ?) RETURNING id`,
		feedID, db.FormatTime(now.Add(-2*time.Hour)))
	clusterID := insertID(t, d,
		`INSERT INTO story_clusters (headline, overview_md, overview_html, first_published_at, last_published_at) VALUES ('Iowa Senate Race Decided', 'Concise neutral overview of the race.', '<p>Concise neutral overview.</p>', ?, ?) RETURNING id`,
		db.FormatTime(now.Add(-2*time.Hour)), db.FormatTime(now.Add(-1*time.Hour)))
	execSeed(t, d, `INSERT INTO story_cluster_articles (cluster_id, article_id) VALUES (?, ?)`, clusterID, articleID)

	acct1 := seedSocialAccount(t, d, "alice.bsky.social", true, false)
	seedSocialShare(t, d, acct1, articleID, "bsky-post-1", now.Add(-45*time.Minute))

	var mu sync.Mutex
	var calls []string
	var lastPatchText string
	kk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.Path)
		mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/bookmarks":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"kk-bm-123"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/bookmarks/kk-bm-123/tags":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"attached":["edition-story"]}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/bookmarks/kk-bm-123":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			lastPatchText, _ = body["text"].(string)
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":"kk-bm-123"}`))
		default:
			t.Errorf("unexpected karakeep request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer kk.Close()

	archiveDir := t.TempDir()
	svc := service.NewArchiveService(d, service.ArchiveConfig{
		ArchiveDir:     archiveDir,
		KarakeepURL:    kk.URL,
		KarakeepAPIKey: "ak2-test-key",
		PublicURL:      "https://edition.onlyarag.com",
	})

	tracked, err := svc.Track(ctx, "cluster", clusterID)
	if err != nil {
		t.Fatalf("Track: %v", err)
	}
	if tracked.KarakeepBookmarkID != "kk-bm-123" || tracked.LastError != "" {
		t.Fatalf("unexpected tracked state: %+v", tracked)
	}
	mdBytes, err := os.ReadFile(filepath.Join(archiveDir, tracked.Filename))
	if err != nil {
		t.Fatalf("read exported md: %v", err)
	}
	md := string(mdBytes)
	if !strings.Contains(md, "Iowa Senate Race Decided") || !strings.Contains(md, "@alice.bsky.social") {
		t.Fatalf("exported markdown missing expected content:\n%s", md)
	}

	// Second SyncAll without changes should not PATCH Karakeep.
	if _, err := svc.SyncAll(ctx); err != nil {
		t.Fatalf("SyncAll no-op: %v", err)
	}
	mu.Lock()
	noOpCallCount := len(calls)
	mu.Unlock()
	if noOpCallCount != 2 {
		t.Fatalf("expected 2 Karakeep calls (POST + tags), got %v", calls)
	}

	// Add a second Bluesky voice -> SyncAll must PATCH the same Karakeep bookmark in place.
	acct2 := seedSocialAccount(t, d, "bob.bsky.social", true, false)
	seedSocialShare(t, d, acct2, articleID, "bsky-post-2", now.Add(-5*time.Minute))

	if _, err := svc.SyncAll(ctx); err != nil {
		t.Fatalf("SyncAll update: %v", err)
	}
	mu.Lock()
	gotCalls := append([]string(nil), calls...)
	gotPatch := lastPatchText
	mu.Unlock()
	if len(gotCalls) != 3 || gotCalls[2] != "PATCH /api/v1/bookmarks/kk-bm-123" {
		t.Fatalf("expected in-place PATCH on update, got calls=%v", gotCalls)
	}
	if !strings.Contains(gotPatch, "@bob.bsky.social") {
		t.Fatalf("updated Karakeep text missing new voice:\n%s", gotPatch)
	}
	mdUpdated, err := os.ReadFile(filepath.Join(archiveDir, tracked.Filename))
	if err != nil {
		t.Fatalf("read updated md: %v", err)
	}
	if !strings.Contains(string(mdUpdated), "@bob.bsky.social") {
		t.Fatalf("updated disk markdown missing new voice")
	}

	// Untrack stops tracking without deleting the saved file.
	if err := svc.Untrack(ctx, "cluster", clusterID); err != nil {
		t.Fatalf("Untrack: %v", err)
	}
	if _, err := os.Stat(filepath.Join(archiveDir, tracked.Filename)); err != nil {
		t.Fatalf("untrack deleted saved markdown file: %v", err)
	}
}

func TestArchiveEnrichMarksOnlyTrackedItems(t *testing.T) {
	d := db.NewTestDB(t)
	ctx := t.Context()
	svc := service.NewArchiveService(d, service.ArchiveConfig{})
	execSeed(t, d, `INSERT INTO tracked_stories (kind, target_id) VALUES ('cluster', 7), ('article', 9)`)

	items := []model.StreamItem{
		{Kind: "cluster", ID: 7},
		{Kind: "article", ID: 7},
		{Kind: "article", ID: 9},
		{Kind: "cluster", ID: 9},
	}
	if err := svc.Enrich(ctx, items); err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{true, false, true, false} {
		if items[i].IsTracked != want {
			t.Errorf("%s:%d IsTracked = %v, want %v", items[i].Kind, items[i].ID, items[i].IsTracked, want)
		}
	}
	if err := svc.Enrich(ctx, nil); err != nil {
		t.Fatalf("Enrich with no items: %v", err)
	}
}

func TestStreamReadsTrackedStateThroughEnricher(t *testing.T) {
	d := db.NewTestDB(t)
	feed := seedFeed(t, d, "Wire")
	id := seedArticle(t, d, feed, articleSpec{Title: "Tracked article", PublishedAt: time.Now().UTC()})
	execSeed(t, d, `INSERT INTO tracked_stories (kind, target_id) VALUES ('article', ?)`, id)
	query := model.StreamQuery{Scope: "all", Filter: "all"}

	stream := service.NewStreamService(d)
	if streamItem(t, mustStream(t, stream, query), "article", id).IsTracked {
		t.Fatal("stream without an enricher reported tracked state")
	}
	stream.WithEnricher(service.NewArchiveService(d, service.ArchiveConfig{}))
	if !streamItem(t, mustStream(t, stream, query), "article", id).IsTracked {
		t.Fatal("stream with the archive enricher did not mark the tracked article")
	}
}
