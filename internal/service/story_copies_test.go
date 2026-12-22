package service_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/obra/edition/internal/config"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/service"
)

func copiesFixture(t *testing.T) (*db.DB, *service.StoryCopyService, int64, int64) {
	t.Helper()
	d := db.NewTestDB(t)
	old := time.Now().UTC().Add(-90 * 24 * time.Hour)
	feedID := seedFeed(t, d, "Battery Weekly")
	full := insertID(t, d, `INSERT INTO articles (feed_id, guid, url, title, author, content_text, extracted_text, extraction_status, is_read, published_at)
		VALUES (?, 'full', 'https://example.com/full', 'Pilot results', 'Jane Reporter', 'Short excerpt', 'The pilot held 11% reserve overnight.', 'ok', 1, ?) RETURNING id`, feedID, db.FormatTime(old))
	excerpt := insertID(t, d, `INSERT INTO articles (feed_id, guid, url, title, content_text, is_read, published_at)
		VALUES (?, 'excerpt', 'https://example.com/excerpt', 'County reacts', 'Only the feed text.', 1, ?) RETURNING id`, feedID, db.FormatTime(old.Add(-time.Hour)))
	clusterID := insertID(t, d, `INSERT INTO story_clusters (headline, overview_md, overview_html, first_published_at, last_published_at)
		VALUES ('Battery pilot reports', 'Edition wrote this overview.', '', ?, ?) RETURNING id`, db.FormatTime(old), db.FormatTime(old))
	for _, id := range []int64{full, excerpt} {
		execSeed(t, d, `INSERT INTO story_cluster_articles (cluster_id, article_id) VALUES (?, ?)`, clusterID, id)
	}
	seedReaction(t, d, "alice.example", full, "post-1", "The second night was the hard part.", old, false)
	seedReaction(t, d, "muted.example", full, "post-2", "Muted voices stay out.", old, true)
	return d, service.NewStoryCopyService(d, config.Features{}), clusterID, full
}

func seedReaction(t *testing.T, d *db.DB, handle string, articleID int64, remoteID, text string, at time.Time, muted bool) {
	t.Helper()
	seedSocialShare(t, d, seedSocialAccount(t, d, handle, true, muted), articleID, remoteID, at)
	execSeed(t, d, `UPDATE social_posts SET text = ? WHERE remote_id = ?`, text, remoteID)
}

func saveCopy(t *testing.T, svc *service.StoryCopyService, kind string, id int64) (*service.StoryCopy, bool) {
	t.Helper()
	saved, created, err := svc.Save(context.Background(), kind, id)
	if err != nil {
		t.Fatalf("Save %s:%d: %v", kind, id, err)
	}
	return saved, created
}

func TestStoryCopyKeepsEvidence(t *testing.T) {
	_, svc, clusterID, _ := copiesFixture(t)
	got, created := saveCopy(t, svc, "cluster", clusterID)
	if !created || got.Version != 1 || got.Title != "Battery pilot reports" || got.SourceCount != 2 || got.ReactionCount != 1 || !got.Live {
		t.Fatalf("copy = %+v created=%v", got, created)
	}
	if got.Summary != "Edition wrote this overview." || got.SummaryHTML != "<p>Edition wrote this overview.</p>\n" {
		t.Errorf("summary = %q", got.Summary)
	}
	first, second := got.Sources[0], got.Sources[1]
	if first.Kept != "article" || first.Body != "The pilot held 11% reserve overnight." || first.Publisher != "Battery Weekly" ||
		first.Author != "Jane Reporter" || first.URL != "https://example.com/full" || first.PublishedAt == nil {
		t.Errorf("full source = %+v", first)
	}
	if second.Kept != "feed" || second.Body != "Only the feed text." {
		t.Errorf("excerpt source = %+v", second)
	}
	if r := got.Reactions[0]; r.Author != "@alice.example" || r.Body != "The second night was the hard part." || r.URL == "" {
		t.Errorf("reaction = %+v", r)
	}
}

func TestStoryCopyVersions(t *testing.T) {
	d, svc, clusterID, full := copiesFixture(t)
	first, _ := saveCopy(t, svc, "cluster", clusterID)

	// Popularity and a rewritten overview are not new evidence.
	execSeed(t, d, `UPDATE social_posts SET like_count = 900, repost_count = 40`)
	execSeed(t, d, `UPDATE story_clusters SET headline = 'Reworded', overview_md = 'Reworded.'`)
	again, created := saveCopy(t, svc, "cluster", clusterID)
	if created || again.ID != first.ID || again.Title != first.Title {
		t.Fatalf("unchanged story made copy %d v%d, created=%v", again.ID, again.Version, created)
	}

	execSeed(t, d, `UPDATE articles SET extracted_text = 'Corrected report.' WHERE id = ?`, full)
	second, created := saveCopy(t, svc, "cluster", clusterID)
	if !created || second.Version != 2 {
		t.Fatalf("changed story = v%d created=%v, want a new v2", second.Version, created)
	}
	seedReaction(t, d, "bob.example", full, "post-3", "A later reaction.", time.Now().UTC(), false)
	if third, created := saveCopy(t, svc, "cluster", clusterID); !created || third.Version != 3 || third.ReactionCount != 2 {
		t.Fatalf("new reaction = %+v created=%v", third, created)
	}

	kept, err := svc.Get(context.Background(), first.ID)
	if err != nil || !reflect.DeepEqual(kept.Sources, first.Sources) || !reflect.DeepEqual(kept.Reactions, first.Reactions) {
		t.Fatalf("first copy changed: %+v, %v", kept, err)
	}
	if list, err := svc.List(context.Background(), "", ""); err != nil || len(list) != 3 || list[0].Version != 3 {
		t.Fatalf("list = %+v, %v", list, err)
	}
}

// TestStoryCopyOutlivesStory is the promise of the feature: cleanup removes the
// originals and the copy still reads the same and can be found.
func TestStoryCopyOutlivesStory(t *testing.T) {
	d, svc, clusterID, full := copiesFixture(t)
	ctx := context.Background()
	before, _ := saveCopy(t, svc, "cluster", clusterID)

	if _, err := service.NewRetentionService(d).Prune(ctx, service.PruneOptions{ArticleDays: 30, UnreadArticleDays: 30, SocialDays: 30}); err != nil {
		t.Fatalf("Prune: %v", err)
	}
	var left int
	if err := d.QueryRow(ctx, `SELECT (SELECT count(*) FROM articles) + (SELECT count(*) FROM story_clusters) + (SELECT count(*) FROM social_posts)`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("cleanup left %d original rows, %v", left, err)
	}

	after, err := svc.Get(ctx, before.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Live {
		t.Error("copy still claims a live story")
	}
	after.Live = before.Live
	if !reflect.DeepEqual(after, before) {
		t.Errorf("copy changed after cleanup:\n%+v\n%+v", after, before)
	}
	if _, _, err := svc.Save(ctx, "article", full); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Save of a removed article = %v, want ErrNotFound", err)
	}
	if hits, err := svc.List(ctx, "second night", ""); err != nil || len(hits) != 1 {
		t.Errorf("search after cleanup = %+v, %v", hits, err)
	}
}

func TestStoryCopySearchAndDelete(t *testing.T) {
	d, svc, clusterID, full := copiesFixture(t)
	ctx := context.Background()
	saved, _ := saveCopy(t, svc, "cluster", clusterID)
	for query, want := range map[string]struct{ kind, url, snippet string }{
		"11% reserve":   {"source", "https://example.com/full", "11% reserve"},
		"second night":  {"reaction", "https://bsky.app/post/post-1", "second night"},
		"wrote this":    {"summary", "", "Edition wrote this"},
		"county reacts": {"source", "https://example.com/excerpt", "County reacts"},
	} {
		hits, err := svc.List(ctx, query, "")
		if err != nil || len(hits) != 1 || hits[0].ID != saved.ID || hits[0].Match == nil {
			t.Errorf("List(%q) = %+v, %v", query, hits, err)
			continue
		}
		if m := hits[0].Match; m.Kind != want.kind || m.URL != want.url || !strings.Contains(m.Snippet, want.snippet) {
			t.Errorf("List(%q) match = %+v, want %+v", query, m, want)
		}
	}
	for _, query := range []string{"Muted voices", "%%%"} {
		if hits, err := svc.List(ctx, query, ""); err != nil || len(hits) != 0 {
			t.Errorf("List(%q) = %+v, %v, want nothing", query, hits, err)
		}
	}

	if err := svc.Delete(ctx, saved.ID); err != nil {
		t.Fatal(err)
	}
	if hits, err := svc.List(ctx, "second night", ""); err != nil || len(hits) != 0 {
		t.Errorf("deleted copy still found: %+v, %v", hits, err)
	}
	if _, err := svc.Get(ctx, saved.ID); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Get deleted = %v", err)
	}
	if err := svc.Delete(ctx, saved.ID); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Delete twice = %v", err)
	}
	var articles int
	if err := d.QueryRow(ctx, `SELECT count(*) FROM articles`).Scan(&articles); err != nil || articles != 2 {
		t.Errorf("deleting a copy changed the originals: %d, %v", articles, err)
	}

	// A standalone article has no summary of its own.
	if one, _ := saveCopy(t, svc, "article", full); one.SourceCount != 1 || one.ReactionCount != 1 || one.Summary != "" || one.Title != "Pilot results" {
		t.Errorf("article copy = %+v", one)
	}
	for _, bad := range []struct {
		kind string
		id   int64
		want error
	}{{"topic", 1, service.ErrInvalidInput}, {"cluster", 0, service.ErrInvalidInput}, {"cluster", 9999, service.ErrNotFound}} {
		if _, _, err := svc.Save(ctx, bad.kind, bad.id); !errors.Is(err, bad.want) {
			t.Errorf("Save(%s, %d) = %v, want %v", bad.kind, bad.id, err, bad.want)
		}
	}
}

// TestStoryCopyIsComplete goes past the limits the live dossier uses. A capped
// copy could hide new material, or change version when only likes changed.
func TestStoryCopyIsComplete(t *testing.T) {
	d, svc, _, full := copiesFixture(t)
	long := strings.Repeat("é", 100_001)
	execSeed(t, d, `UPDATE articles SET extracted_text = ? WHERE id = ?`, long, full)
	account := seedSocialAccount(t, d, "busy.example", false, false)
	for i := range 200 {
		seedSocialShare(t, d, account, full, fmt.Sprintf("busy-%d", i), time.Now().UTC())
	}
	first, _ := saveCopy(t, svc, "article", full)
	if first.Sources[0].Body != long || first.ReactionCount != 201 || len(first.Reactions) != 201 {
		t.Fatalf("copy kept %d runes and %d reactions, want %d and 201", len([]rune(first.Sources[0].Body)), first.ReactionCount, len([]rune(long)))
	}

	execSeed(t, d, `UPDATE social_posts SET like_count = 5000 WHERE remote_id = 'busy-0'`)
	if again, created := saveCopy(t, svc, "article", full); created || again.ID != first.ID {
		t.Errorf("likes alone made version %d", again.Version)
	}
	execSeed(t, d, `UPDATE articles SET extracted_text = ? WHERE id = ?`, long+"!", full)
	if second, created := saveCopy(t, svc, "article", full); !created || second.Version != 2 {
		t.Errorf("text added at the end gave version %d, created=%v", second.Version, created)
	}
	seedSocialShare(t, d, account, full, "busy-last", time.Now().UTC())
	if third, created := saveCopy(t, svc, "article", full); !created || third.ReactionCount != 202 {
		t.Errorf("one more reaction gave %d reactions, created=%v", third.ReactionCount, created)
	}

	execSeed(t, d, `UPDATE articles SET extracted_text = '', content_text = ' ' WHERE id = ?`, full)
	if link, _ := saveCopy(t, svc, "article", full); link.Sources[0].Kept != "link" || link.Sources[0].Body != "" {
		t.Errorf("source without text = %+v", link.Sources[0])
	}
}

// TestStoryCopySearchFindsEveryCopy guards against one busy discussion using up
// the results.
func TestStoryCopySearchFindsEveryCopy(t *testing.T) {
	d, svc, _, full := copiesFixture(t)
	other := insertID(t, d, `INSERT INTO articles (feed_id, guid, url, title, content_text, published_at)
		SELECT feed_id, 'other', 'https://example.com/other', 'Other story', 'A long report that mentions a link shared once, among many other words about the county and its substations.', published_at
		FROM articles WHERE id = ? RETURNING id`, full)
	quiet, _ := saveCopy(t, svc, "article", other)
	account := seedSocialAccount(t, d, "busy.example", false, false)
	for i := range 1001 {
		seedSocialShare(t, d, account, full, fmt.Sprintf("busy-%d", i), time.Now().UTC())
	}
	busy, _ := saveCopy(t, svc, "article", full)
	hits, err := svc.List(context.Background(), "shared link", "")
	if err != nil || len(hits) != 2 || hits[0].ID != busy.ID || hits[1].ID != quiet.ID {
		t.Fatalf("search found %d copies, %v, want both", len(hits), err)
	}
}

// A tag filters story copies the way it filters stories: renamed tags and
// broader tags match too. Without AI tags there is no tag filter.
func TestStoryCopyTagFilter(t *testing.T) {
	d, _, clusterID, full := copiesFixture(t)
	ctx := context.Background()
	execSeed(t, d, `INSERT INTO story_ai_enrichment (kind, target_id, ai_tags_json) VALUES ('cluster', ?, '["grid-storage"]'), ('article', ?, '["ferries"]')`, clusterID, full)
	svc := service.NewStoryCopyService(d, config.Features{AITags: true, TagTaxonomy: true})
	grid, _ := saveCopy(t, svc, "cluster", clusterID)
	ferries, _ := saveCopy(t, svc, "article", full)
	execSeed(t, d, `INSERT INTO tag_rules (slug, alias_of, parent_slug) VALUES ('grid-storage', 'batteries', NULL), ('batteries', NULL, 'energy')`)

	plain := service.NewStoryCopyService(d, config.Features{AITags: true})
	off := service.NewStoryCopyService(d, config.Features{})
	for _, tc := range []struct {
		name       string
		svc        *service.StoryCopyService
		query, tag string
		want       []int64
	}{
		{"exact", svc, "", "ferries", []int64{ferries.ID}},
		{"renamed", svc, "", "batteries", []int64{grid.ID}},
		{"old name", svc, "", "grid-storage", []int64{grid.ID}},
		{"broader", svc, "", "energy", []int64{grid.ID}},
		{"unknown", svc, "", "sports", []int64{}},
		{"with words", svc, "second night", "ferries", []int64{ferries.ID}},
		{"words elsewhere", svc, "county reacts", "ferries", []int64{}},
		{"no rules", plain, "", "grid-storage", []int64{grid.ID}},
		{"no rules, new name", plain, "", "batteries", []int64{}},
		{"tags off", off, "", "ferries", []int64{ferries.ID, grid.ID}},
	} {
		hits, err := tc.svc.List(ctx, tc.query, tc.tag)
		got := make([]int64, 0, len(hits))
		for _, hit := range hits {
			got = append(got, hit.ID)
		}
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: List(%q, %q) = %v, %v, want %v", tc.name, tc.query, tc.tag, got, err, tc.want)
		}
	}
}
