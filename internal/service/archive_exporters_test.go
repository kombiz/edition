package service_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/service"
)

func TestArchiveFullTextAndPreviousCoverage(t *testing.T) {
	d := db.NewTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	feed := seedFeed(t, d, "Reports")
	article := seedArticle(t, d, feed, articleSpec{
		Title: "Report", PublishedAt: now,
		ExtractedText: "Lead.\r\n\r\n" + strings.Repeat("界", 90_000) + "\nSecond paragraph.\n" + strings.Repeat("界", 15_000) + "Outside limit.",
	})
	coverage := service.NewCoverageService(d, nil, nil, "test-embeddings", "")
	execSeed(t, d, `INSERT INTO previous_coverage_cache (target_type, target_id, embedding_model, items_json)
		VALUES ('article', ?, 'test-embeddings', '[{"headline":"First report","url":"https://example.com/prior"}]')`, article)
	short := service.NewArchiveService(d, service.ArchiveConfig{})
	doc, err := short.BuildMarkdown(ctx, "article", article)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(doc.Markdown, "Second paragraph.") || strings.Contains(doc.Markdown, "Previous coverage") {
		t.Fatal("default dossier should contain excerpts and omit unavailable coverage")
	}
	full := service.NewArchiveService(d, service.ArchiveConfig{FullText: true, Coverage: coverage})
	doc, err = full.BuildMarkdown(ctx, "article", article)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc.Markdown, "\n  > Second paragraph.\n") ||
		strings.Contains(doc.Markdown, "Outside limit.") || strings.Count(doc.Markdown, "界") > 101_200 {
		t.Fatal("full dossier should keep paragraph breaks and respect the rune limit")
	}
	if !strings.Contains(doc.Markdown, "## Previous coverage\n\n- [First report](https://example.com/prior)") ||
		len(doc.RelatedCoverage) != 1 || doc.RelatedCoverage[0].URL != "https://example.com/prior" {
		t.Fatal("previous coverage missing from the Markdown or structured bundle")
	}
	if len(doc.Sources) != 1 || doc.Sources[0].URL == "" {
		t.Fatal("structured source URL missing")
	}
}

func TestArchiveWebhookSignsRetriesAndSkipsUnchangedBundle(t *testing.T) {
	d := db.NewTestDB(t)
	ctx := context.Background()
	feed := seedFeed(t, d, "Reports")
	article := seedArticle(t, d, feed, articleSpec{Title: "Report", PublishedAt: time.Now().UTC()})
	const secret = "webhook-test-secret"
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" ||
			r.Header.Get("X-Edition-Signature-256") != "sha256="+hex.EncodeToString(mac.Sum(nil)) {
			t.Error("unexpected webhook request or signature")
		}
		var bundle service.StoryBundle
		if err := json.Unmarshal(body, &bundle); err != nil || bundle.ID != article || bundle.ContentHash == "" ||
			len(bundle.Sources) != 1 || bundle.Sources[0].URL != "https://example.com/articles/report" {
			t.Errorf("invalid webhook bundle: %v", err)
		}
		if attempts.Add(1) == 1 {
			http.Error(w, "private response data", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	dir := t.TempDir()
	cfg := service.ArchiveConfig{
		ArchiveDir: dir, WebhookURL: server.URL, WebhookSecret: secret, AllowPrivateFeeds: true,
	}
	archive := service.NewArchiveService(d, cfg)
	first, err := archive.Track(ctx, "article", article)
	if err != nil || first.LastError != "webhook: HTTP 503" {
		t.Fatalf("first sync = %+v, %v", first, err)
	}
	filename := filepath.Join(dir, first.Filename)
	marker := time.Unix(1_000_000, 0)
	if err := os.Chtimes(filename, marker, marker); err != nil {
		t.Fatal(err)
	}

	archive = service.NewArchiveService(d, cfg)
	for range 2 {
		got, err := archive.SyncOne(ctx, "article", article, false)
		if err != nil || got.LastError != "" {
			t.Fatalf("retry sync = %+v, %v", got, err)
		}
	}
	if attempts.Load() != 2 {
		t.Fatalf("webhook attempts = %d, want one failure and one retry", attempts.Load())
	}
	file, err := os.Stat(filename)
	if err != nil {
		t.Fatal(err)
	}
	if !file.ModTime().Equal(marker) {
		t.Fatal("webhook failure caused a successful Markdown export to be rewritten")
	}
}

func TestArchiveWebhookBlocksPrivateTargetsAndRedirects(t *testing.T) {
	var delivered atomic.Int32
	next := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		delivered.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer next.Close()
	var redirects atomic.Int32
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirects.Add(1)
		if r.Header.Get("X-Edition-Signature-256") != "" {
			t.Error("unexpected signature without a signing secret")
		}
		http.Redirect(w, r, next.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	for _, tc := range []struct {
		url   string
		want  string
		allow bool
	}{
		{url: next.URL, want: "webhook: delivery failed: connection failed"},
		{url: redirect.URL, want: "webhook: HTTP 307", allow: true},
	} {
		d := db.NewTestDB(t)
		feed := seedFeed(t, d, "Reports")
		article := seedArticle(t, d, feed, articleSpec{Title: "Report", PublishedAt: time.Now().UTC()})
		archive := service.NewArchiveService(d, service.ArchiveConfig{WebhookURL: tc.url, AllowPrivateFeeds: tc.allow})
		got, err := archive.Track(context.Background(), "article", article)
		if err != nil || got.LastError != tc.want {
			t.Fatalf("sync = %+v, %v", got, err)
		}
	}
	if delivered.Load() != 0 || redirects.Load() != 1 {
		t.Fatalf("private receiver got %d deliveries, redirect receiver got %d", delivered.Load(), redirects.Load())
	}
}

func TestArchiveKarakeepListResumesAndDeduplicates(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	feed := seedFeed(t, d, "Reports")
	now := time.Now().UTC()
	article := seedArticle(t, d, feed, articleSpec{Title: "Report", PublishedAt: now})
	cluster := seedCluster(t, d, "The Story", now, article)
	topic := seedTopic(t, d, "energy-policy", "Energy Policy")
	addArticleTopic(t, d, article, topic, 1)
	account := retentionSeedAccount(t, d, "reader", true, false)
	post := retentionSeedPost(t, d, account, "comment", now)
	retentionAttachCluster(t, d, post, cluster)

	// A source and a social reaction can reference the same URL.
	duplicate := retentionSeedPost(t, d, account, "duplicate", now)
	retentionAttachArticle(t, d, duplicate, article)
	execSeed(t, d, `UPDATE social_posts SET post_url = 'https://example.com/articles/report#anchor' WHERE id = ?`, duplicate)

	var mu sync.Mutex
	createdLinks := map[string]int{}
	tagged := map[string]bool{}
	attached := map[string]bool{}
	var lists, notes, patches, requests, linksCreated int
	var linkAttachFailed, sourceBookmarkDeleted bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		requests++
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer karakeep-test-key" {
			t.Error("missing Karakeep authorization")
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/lists":
			var list map[string]string
			if err := json.NewDecoder(r.Body).Decode(&list); err != nil || list["name"] != "The Story" || list["icon"] == "" {
				t.Errorf("invalid list payload: %v, %v", list, err)
			}
			lists++
			fmt.Fprint(w, `{"id":"story-list"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/bookmarks":
			var bookmark map[string]string
			if err := json.NewDecoder(r.Body).Decode(&bookmark); err != nil || bookmark["title"] == "" {
				t.Errorf("invalid bookmark payload: %v, %v", bookmark, err)
			}
			switch bookmark["type"] {
			case "text":
				notes++
				if !strings.Contains(bookmark["text"], "The Story") {
					t.Error("dossier Markdown missing from bookmark")
				}
				fmt.Fprint(w, `{"id":"dossier"}`)
			case "link":
				createdLinks[bookmark["url"]]++
				linksCreated++
				fmt.Fprintf(w, `{"id":"link-%d"}`, linksCreated)
			default:
				t.Errorf("unexpected bookmark type %q", bookmark["type"])
			}
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/bookmarks/dossier":
			patches++
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/tags"):
			var payload struct {
				Tags []struct {
					Name string `json:"tagName"`
				} `json:"tags"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			var names []string
			for _, tag := range payload.Tags {
				names = append(names, tag.Name)
			}
			if !slices.Contains(names, "edition-story") || !slices.Contains(names, "energy-policy") {
				t.Errorf("missing story or topic tag: %v", names)
			}
			if sourceBookmarkDeleted && r.URL.Path == "/api/v1/bookmarks/link-1/tags" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			tagged[strings.TrimSuffix(r.URL.Path, "/tags")] = true
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v1/lists/story-list/bookmarks/"):
			if strings.HasSuffix(r.URL.Path, "/link-1") && !linkAttachFailed {
				linkAttachFailed = true
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			attached[r.URL.Path] = true
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected Karakeep request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	// Preserve a text bookmark created by the older Edition release.
	execSeed(t, d, `INSERT INTO tracked_stories (kind, target_id, karakeep_bookmark_id)
		VALUES ('cluster', ?, 'dossier')`, cluster)
	cfg := service.ArchiveConfig{KarakeepURL: server.URL, KarakeepAPIKey: "karakeep-test-key", KarakeepMode: "list"}
	archive := service.NewArchiveService(d, cfg)
	first, err := archive.SyncOne(ctx, "cluster", cluster, false)
	if err != nil || first.LastError != "karakeep: attach link to list: HTTP 503" {
		t.Fatalf("first sync = %+v, %v", first, err)
	}
	var listID string
	if err := d.QueryRow(ctx, `SELECT karakeep_list_id FROM tracked_stories WHERE kind = 'cluster' AND target_id = ?`, cluster).Scan(&listID); err != nil || listID != "story-list" {
		t.Fatalf("saved list ID = %q, %v", listID, err)
	}

	archive = service.NewArchiveService(d, cfg)
	retry, err := archive.SyncOne(ctx, "cluster", cluster, false)
	if err != nil || retry.LastError != "" {
		t.Fatalf("retry sync = %+v, %v", retry, err)
	}
	mu.Lock()
	before := requests
	mu.Unlock()
	if _, err := archive.SyncOne(ctx, "cluster", cluster, false); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if requests != before {
		t.Error("unchanged bundle made Karakeep calls")
	}
	mu.Unlock()
	newPost := retentionSeedPost(t, d, account, "new-comment", now.Add(time.Minute))
	retentionAttachCluster(t, d, newPost, cluster)
	updated, err := archive.SyncOne(ctx, "cluster", cluster, false)
	if err != nil || updated.LastError != "" {
		t.Fatalf("updated sync = %+v, %v", updated, err)
	}
	mu.Lock()
	if lists != 1 || notes != 0 || patches != 3 || len(attached) != 4 || len(tagged) != 4 {
		t.Errorf("lists=%d notes=%d patches=%d attached=%v tagged=%v", lists, notes, patches, attached, tagged)
	}
	for _, url := range []string{"https://example.com/articles/report", "https://bsky.app/profile/test/post/comment", "https://bsky.app/profile/test/post/new-comment"} {
		if createdLinks[url] != 1 {
			t.Errorf("created %q %d times, want once", url, createdLinks[url])
		}
	}

	sourceBookmarkDeleted = true
	delete(attached, "/api/v1/lists/story-list/bookmarks/link-1")
	delete(tagged, "/api/v1/bookmarks/link-1")
	mu.Unlock()

	newTopic := seedTopic(t, d, "renewable-energy", "Renewable Energy")
	addArticleTopic(t, d, article, newTopic, 1)
	missing, err := archive.SyncOne(ctx, "cluster", cluster, false)
	if err != nil || missing.LastError != "karakeep: tag link bookmark: HTTP 404" {
		t.Fatalf("sync with deleted link = %+v, %v", missing, err)
	}
	recovered, err := archive.SyncOne(ctx, "cluster", cluster, false)
	if err != nil || recovered.LastError != "" {
		t.Fatalf("sync after deleted link = %+v, %v", recovered, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if lists != 1 || notes != 0 || createdLinks["https://example.com/articles/report"] != 2 ||
		!attached["/api/v1/lists/story-list/bookmarks/link-4"] || !tagged["/api/v1/bookmarks/link-4"] {
		t.Fatalf("replacement bookmark failed to join the existing list: created=%v attached=%v tagged=%v", createdLinks, attached, tagged)
	}
}
