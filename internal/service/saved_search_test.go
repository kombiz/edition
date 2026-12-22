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

// A comment on the story finds the saved article and comes back as the passage
// that matched.
func TestSavedSearchFindsComments(t *testing.T) {
	d := db.NewTestDB(t)
	svc := service.NewStreamService(d)
	now := time.Now().UTC()
	feedID := seedFeed(t, d, "Battery Weekly")
	savedAt := now.Add(-time.Hour)
	saved := seedArticle(t, d, feedID, articleSpec{Title: "Pilot results", ContentText: "The battery held overnight.", PublishedAt: now, IsSaved: true, SavedAt: &savedAt})
	sibling := seedArticle(t, d, feedID, articleSpec{Title: "County reacts", ContentText: "Officials respond.", PublishedAt: now})
	elsewhere := seedArticle(t, d, feedID, articleSpec{Title: "Other story", ContentText: "Unrelated.", PublishedAt: now})
	cluster := seedCluster(t, d, "Battery pilot", now, saved, sibling)
	seedReaction(t, d, "alice.example", saved, "own", "The second night was the hard part.", now, false)
	seedReaction(t, d, "bo.example", sibling, "sibling", "Substations hummed until dawn.", now, false)
	seedReaction(t, d, "cy.example", elsewhere, "story", "Lanterns lit the control room.", now, false)
	execSeed(t, d, `UPDATE social_post_attachments SET article_id = NULL, cluster_id = ? WHERE social_post_id = (SELECT id FROM social_posts WHERE remote_id = 'story')`, cluster)
	seedReaction(t, d, "muted.example", saved, "muted", "Muted voices stay out.", now, true)
	seedReaction(t, d, "dee.example", elsewhere, "far", "Penguins march elsewhere.", now, false)
	execSeed(t, d, `UPDATE social_posts SET quoted_text = 'Cranes returned at noon' WHERE remote_id = 'own'`)

	for query, want := range map[string]struct{ author, passage string }{
		"second night":      {"alice.example", "second night"},
		"nights batteries":  {"alice.example", "second night"}, // a word from the article, one from the comment
		"weekly hummed":     {"bo.example", "hummed until dawn"},
		"lantern":           {"cy.example", "Lanterns lit"},
		"cranes":            {"alice.example", "Cranes returned"},
		"battery overnight": {}, // the article itself matches, so there is no comment to explain it
		"weekly":            {},
	} {
		page := mustStream(t, svc, model.StreamQuery{Scope: "saved", Query: query})
		if got := pageItemIDs(page); !slices.Equal(got, []int64{saved}) {
			t.Errorf("saved search %q = %v, want %d", query, got, saved)
			continue
		}
		match := page.Items[0].Match
		if want.author == "" {
			if match != nil {
				t.Errorf("saved search %q match = %+v, want none", query, match)
			}
			continue
		}
		if match == nil || match.Author != want.author || !strings.Contains(match.Snippet, want.passage) || !strings.HasPrefix(match.URL, "https://bsky.app/post/") {
			t.Errorf("saved search %q match = %+v, want %+v", query, match, want)
		}
	}
	for _, query := range []string{
		"night lanterns", // two different comments
		"muted voices", "penguins", "night -hard", "night -battery",
	} {
		requireSavedSearch(t, svc, query)
	}
	// Every ordering of Saved explains its matches.
	for _, q := range []model.StreamQuery{{Sort: "ranked"}, {Filter: "unread"}} {
		q.Scope, q.Query = "saved", "hummed"
		if page := mustStream(t, svc, q); len(page.Items) != 1 || page.Items[0].Match == nil {
			t.Errorf("%+v = %+v, want one explained match", q, page.Items)
		}
	}

	// The index follows edits and cleanup. A new like count changes nothing.
	execSeed(t, d, `UPDATE social_posts SET text = 'Rewritten remark', like_count = 5 WHERE remote_id = 'own'`)
	requireSavedSearch(t, svc, "second night")
	requireSavedSearch(t, svc, "remark", saved)
	execSeed(t, d, `UPDATE social_posts SET text = text, like_count = 9 WHERE remote_id = 'own'`)
	requireSavedSearch(t, svc, "remark", saved)
	execSeed(t, d, `DELETE FROM social_posts WHERE remote_id = 'own'`)
	requireSavedSearch(t, svc, "remark")
	execSeed(t, d, `INSERT INTO social_posts_fts (social_posts_fts, rank) VALUES ('integrity-check', 1)`)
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
	hits, err := svc.List(context.Background(), "weekly reserve", "")
	if err != nil || len(hits) != 1 || hits[0].ID != saved.ID || hits[0].Match == nil || hits[0].Match.Title != "Pilot results" {
		t.Errorf("List = %+v, %v", hits, err)
	}
}
