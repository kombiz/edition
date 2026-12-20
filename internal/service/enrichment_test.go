package service_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/obra/edition/internal/config"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/jobs"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

type enrichmentGenerator struct {
	calls int
}

func (g *enrichmentGenerator) GenerateJSON(_ context.Context, _ string, prompt string, input string, out any) error {
	g.calls++
	if !strings.Contains(input, "Battery") {
		panic("enrichment input did not contain the source title")
	}
	response := `{"tags":[" GRID storage ","grid-storage","AC / DC"," !!! ","https://example.com","2026","battery","Power Lines","research","unused"]}`
	if strings.Contains(prompt, "news headline") {
		response = `{"headline":"Battery buildout gains pace"}`
	} else if prompt == "Use a shorter headline." {
		response = `{"headline":"Battery buildout grows"}`
	}
	return json.Unmarshal([]byte(response), out)
}

func TestEnrichmentRefreshStreamAndArchive(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	queue := jobs.NewQueue(d)
	feed := seedFeed(t, d, "Utility News")
	now := time.Now().UTC()
	tagged := seedArticle(t, d, feed, articleSpec{Title: "Battery article", PublishedAt: now.Add(-time.Hour)})
	seedArticle(t, d, feed, articleSpec{Title: "Unrelated article", PublishedAt: now})
	member := seedArticle(t, d, feed, articleSpec{Title: "Battery cluster source", PublishedAt: now})
	cluster := seedCluster(t, d, "Battery cluster", now, member)
	addArticleTopic(t, d, tagged, seedTopic(t, d, "grid-storage", "Grid Storage"), 1)

	flags := config.Features{AIHeadlines: true, AITags: true}
	prompts := service.NewPromptService(d).WithFeatures(flags)
	llm := &enrichmentGenerator{}
	svc := service.NewEnrichmentService(d, queue, llm, prompts, "test-model", flags)
	queue.Register(service.JobKindEnrichStory, svc.RunJob)
	run := func(kind string, id int64, automatic bool) {
		t.Helper()
		if err := svc.Enqueue(ctx, kind, id, automatic); err != nil {
			t.Fatal(err)
		}
		if worked, err := queue.RunOnce(ctx); !worked || err != nil {
			t.Fatalf("RunOnce = %v, %v", worked, err)
		}
	}
	run("article", tagged, true)
	run("cluster", cluster, false)
	run("article", tagged, false)
	if llm.calls != 4 {
		t.Fatalf("expected generation once per target and prompt, got %d calls", llm.calls)
	}
	if err := svc.Enqueue(ctx, "article", member, true); err != nil {
		t.Fatal(err)
	}
	if worked, err := queue.RunOnce(ctx); worked || err != nil {
		t.Fatalf("enqueued background work for a clustered article: %v, %v", worked, err)
	}
	if _, err := prompts.UpdatePrompt(ctx, model.PromptAIHeadline, "Use a shorter headline."); err != nil {
		t.Fatal(err)
	}
	run("article", tagged, false)

	query := model.StreamQuery{Scope: "feed", ScopeID: feed, Sort: "chrono", Tag: "grid-storage", Limit: 1}
	stream := service.NewStreamService(d).WithFeatures(flags)
	page, err := stream.GetStream(ctx, query)
	if err != nil || len(page.Items) != 1 || page.HasMore {
		t.Fatalf("filtered feed page = %+v, %v", page, err)
	}
	item := page.Items[0]
	wantTags := []string{"grid-storage", "ac-dc", "battery", "power-lines", "research"}
	if item.ID != tagged || item.AIHeadline != "Battery buildout grows" || !slices.Equal(item.AITags, wantTags) {
		t.Fatalf("enriched item = %+v", item)
	}
	page, err = stream.GetStream(ctx, model.StreamQuery{Scope: "all", Tag: "grid-storage"})
	if err != nil || len(page.Items) != 2 || !slices.ContainsFunc(page.Items, func(item model.StreamItem) bool {
		return item.Kind == "cluster" && item.ID == cluster && item.AIHeadline == "Battery buildout gains pace"
	}) {
		t.Fatalf("expected both enriched targets, got %+v, %v", page, err)
	}

	archive := service.NewArchiveService(d, service.ArchiveConfig{Features: flags})
	bundle, err := archive.BuildMarkdown(ctx, "article", tagged)
	wantExportTags := []string{"ac-dc", "battery", "edition-story", "grid-storage", "power-lines", "research"}
	if err != nil || bundle.Title != "Battery buildout grows" || !slices.Equal(bundle.AITags, wantTags) ||
		!slices.Equal(bundle.Tags, wantExportTags) || !strings.Contains(bundle.Markdown, `tags: ["ac-dc", "battery", "edition-story", "grid-storage", "power-lines", "research"]`) {
		t.Fatalf("enriched bundle = %+v, %v", bundle, err)
	}

	disabled := service.NewStreamService(d)
	page, err = disabled.GetStream(ctx, query)
	if err != nil || len(page.Items) != 1 || !page.HasMore || page.Items[0].ID == tagged {
		t.Fatalf("disabled tags must leave feed paging alone: %+v, %v", page, err)
	}
	article, err := disabled.GetArticle(ctx, tagged)
	if err != nil || article.AIHeadline != "" || len(article.AITags) != 0 {
		t.Fatalf("disabled article = %+v, %v", article, err)
	}
	stockBundle, err := service.NewArchiveService(d, service.ArchiveConfig{}).BuildMarkdown(ctx, "article", tagged)
	if err != nil || stockBundle.Title != "Battery article" || !strings.Contains(stockBundle.Markdown, "tags: [edition-story]") || stockBundle.Filename != bundle.Filename {
		t.Fatalf("stock bundle = %+v, %v", stockBundle, err)
	}
	var count int
	if err := d.QueryRow(ctx, `SELECT count(*) FROM story_ai_enrichment`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("enrichment rows = %d, %v", count, err)
	}
}
