package service_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

func requireSavedSearch(t *testing.T, svc *service.StreamService, query string, want ...int64) {
	t.Helper()
	page := mustStream(t, svc, model.StreamQuery{Scope: "saved", Query: query})
	if got := pageItemIDs(page); !slices.Equal(got, want) {
		t.Errorf("saved search %q = %v, want %v", query, got, want)
	}
}

// A reader may remember where a saved article came from, who wrote it, or what
// they noted about it, along with a word from the text.
func TestSavedSearchFindsSourceAuthorAndNote(t *testing.T) {
	d := db.NewTestDB(t)
	svc := service.NewStreamService(d)
	now := time.Now().UTC()
	feedID := seedFeed(t, d, "Économie Weekly")
	savedAt := now.Add(-time.Hour)
	spec := articleSpec{Title: "Pilot results", Author: "Jane Reporter", ContentText: "The battery held overnight.", PublishedAt: now, IsSaved: true, SavedAt: &savedAt}
	feedSaved := seedArticle(t, d, feedID, spec)
	spec.Title, spec.IsSaved, spec.SavedAt = "Not saved", false, nil
	other := seedArticle(t, d, feedID, spec)
	clippedAt := now.Add(-2 * time.Hour)
	clip := seedSavedArticle(t, d, loadManualFeedID(t, d), "Clipped page", now, false, true, &clippedAt,
		`{"site_name":"Harbor Ledger","domain":"harbor.example","note":"Compare storage budgets"}`, "ok", "")

	for query, want := range map[string][]int64{
		"weekly":                {feedSaved},
		"economie battery":      {feedSaved}, // the source and the text together, without the accent
		"reporter overnight":    {feedSaved},
		`"jane reporter"`:       {feedSaved},
		"harbor ledger":         {clip},
		"budget readable":       {clip}, // a word form of the note, with a word from the text
		"harbor battery":        nil,    // two different articles
		"weekly -battery":       nil,
		"readable -harbor":      nil,
		"-harbor":               {clip}, // only an exclusion searches for the word itself
		"%%%":                   nil,
		strings.Repeat("a ", 5): nil,
	} {
		requireSavedSearch(t, svc, query, want...)
	}

	// The index follows every change to a saved article and its feed.
	execSeed(t, d, `UPDATE articles SET source_meta = json_set(source_meta, '$.note', 'Ask Priya') WHERE id = ?`, clip)
	requireSavedSearch(t, svc, "budgets")
	requireSavedSearch(t, svc, "priya", clip)
	execSeed(t, d, `UPDATE feeds SET title = 'Grid Digest' WHERE id = ?`, feedID)
	requireSavedSearch(t, svc, "weekly")
	requireSavedSearch(t, svc, "digest", feedSaved)
	execSeed(t, d, `UPDATE articles SET is_saved = 1, saved_at = ? WHERE id = ?`, db.FormatTime(now), other)
	requireSavedSearch(t, svc, "digest", other, feedSaved)
	execSeed(t, d, `UPDATE articles SET is_saved = 0 WHERE id = ?`, feedSaved)
	requireSavedSearch(t, svc, "digest", other)
	execSeed(t, d, `DELETE FROM articles WHERE id = ?`, other)
	requireSavedSearch(t, svc, "digest")
	var rows int
	if err := d.QueryRow(context.Background(), `SELECT count(*) FROM saved_articles_fts`).Scan(&rows); err != nil || rows != 1 {
		t.Errorf("index keeps %d rows, %v, want only the clip", rows, err)
	}

	// Other streams search the text, as before.
	if page := mustStream(t, svc, model.StreamQuery{Scope: "all", Filter: "all", Query: "digest"}); len(page.Items) != 0 {
		t.Errorf("all stream matched a source name: %v", pageItemIDs(page))
	}
}

// A pasted paragraph is a long query, not an error.
func TestSavedSearchAcceptsManyWords(t *testing.T) {
	svc := service.NewStreamService(db.NewTestDB(t))
	var words strings.Builder
	for i := range 1500 {
		fmt.Fprintf(&words, "word%d ", i)
	}
	requireSavedSearch(t, svc, words.String())
}

func TestStoryCopySearchFindsPublisher(t *testing.T) {
	_, svc, clusterID, _ := copiesFixture(t)
	saved, _ := saveCopy(t, svc, "cluster", clusterID)
	hits, err := svc.List(context.Background(), "weekly reserve")
	if err != nil || len(hits) != 1 || hits[0].ID != saved.ID || hits[0].Match == nil || hits[0].Match.Title != "Pilot results" {
		t.Errorf("List = %+v, %v", hits, err)
	}
}
