package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// scriptedGenerator answers each kind of prompt from its own list, in order.
type scriptedGenerator struct {
	headlines, tags []string
	prompts         []string
}

func (g *scriptedGenerator) GenerateJSON(_ context.Context, _ string, prompt string, _ string, out any) error {
	g.prompts = append(g.prompts, prompt)
	answers := &g.tags
	if strings.Contains(prompt, "news headline") {
		answers = &g.headlines
	}
	if len(*answers) == 0 {
		return errors.New("unexpected extra call")
	}
	answer := (*answers)[0]
	*answers = (*answers)[1:]
	return json.Unmarshal([]byte(answer), out)
}

// A headline or tag list the model gets wrong costs one more question. It never
// fails the story or takes the other half down with it.
func TestEnrichmentAsksOnceMoreThenMovesOn(t *testing.T) {
	long := strings.Repeat("é", 91)
	limit := strings.Repeat("é", 90)
	for _, tc := range []struct {
		name            string
		headlines, tags []string
		wantHeadline    string
		wantTags        []string
	}{
		{"fits at the limit", []string{limit}, []string{`["grid","storage"]`}, limit, []string{"grid", "storage"}},
		{"shortened", []string{long, "Short and clear"}, []string{`["grid","storage"]`}, "Short and clear", []string{"grid", "storage"}},
		{"still too long", []string{long, long}, []string{`["grid","storage"]`}, "", []string{"grid", "storage"}},
		{"empty twice", []string{"", " "}, []string{`["grid","storage"]`}, "", []string{"grid", "storage"}},
		{"one tag, then two", []string{"Fine"}, []string{`["grid"]`, `["grid","storage"]`}, "Fine", []string{"grid", "storage"}},
		{"one tag twice", []string{"Fine"}, []string{`["grid"]`, `["grid"]`}, "Fine", []string{"grid"}},
		{"no tags", []string{"Fine"}, []string{`[]`, `null`}, "Fine", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			d := db.NewTestDB(t)
			id := seedArticle(t, d, seedFeed(t, d, "Utility News"), articleSpec{Title: "Battery article", PublishedAt: time.Now().UTC()})
			flags := config.Features{AIHeadlines: true, AITags: true}
			llm := &scriptedGenerator{}
			for _, headline := range tc.headlines {
				body, _ := json.Marshal(map[string]string{"headline": headline})
				llm.headlines = append(llm.headlines, string(body))
			}
			for _, tags := range tc.tags {
				llm.tags = append(llm.tags, `{"tags":`+tags+`}`)
			}
			svc := service.NewEnrichmentService(d, jobs.NewQueue(d), llm, service.NewPromptService(d).WithFeatures(flags), "test-model", flags)
			payload := []byte(fmt.Sprintf(`{"kind":"article","id":%d}`, id))
			for range 2 { // the second run finds nothing new to do
				if err := svc.RunJob(ctx, payload); err != nil {
					t.Fatal(err)
				}
			}
			if len(llm.headlines)+len(llm.tags) != 0 {
				t.Errorf("unused answers: %+v", llm)
			}
			article, err := service.NewStreamService(d).WithFeatures(flags).GetArticle(ctx, id)
			if err != nil || article.AIHeadline != tc.wantHeadline || !slices.Equal(article.AITags, tc.wantTags) {
				t.Errorf("article = %q %v, %v", article.AIHeadline, article.AITags, err)
			}
			// Tag review reads this list too, so "no tags" must be an empty list.
			if review, err := service.NewStreamService(d).GetTagReview(ctx); err != nil || len(review.Candidates) != len(tc.wantTags) {
				t.Errorf("tag review = %v, %v", review.Candidates, err)
			}
			if tc.name == "shortened" && !strings.Contains(llm.prompts[1], "91 characters") {
				t.Errorf("follow-up does not say what was wrong: %q", llm.prompts[1])
			}
		})
	}
}

// A refresh that gets nothing usable keeps the headline and tags the story had.
func TestEnrichmentRefreshKeepsWhatItHad(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	id := seedArticle(t, d, seedFeed(t, d, "Utility News"), articleSpec{Title: "Battery article", PublishedAt: time.Now().UTC()})
	flags := config.Features{AIHeadlines: true, AITags: true}
	long := `{"headline":"` + strings.Repeat("x", 91) + `"}`
	llm := &scriptedGenerator{
		headlines: []string{`{"headline":"Good headline"}`, long, long},
		tags:      []string{`{"tags":["grid","storage"]}`, `{"tags":[]}`, `{"tags":[]}`},
	}
	svc := service.NewEnrichmentService(d, jobs.NewQueue(d), llm, service.NewPromptService(d).WithFeatures(flags), "test-model", flags)
	payload := []byte(fmt.Sprintf(`{"kind":"article","id":%d}`, id))
	for _, title := range []string{"Battery article", "Battery article, updated", "Battery article, updated"} {
		execSeed(t, d, `UPDATE articles SET title = ? WHERE id = ?`, title, id)
		if err := svc.RunJob(ctx, payload); err != nil {
			t.Fatal(err)
		}
	}
	article, err := service.NewStreamService(d).WithFeatures(flags).GetArticle(ctx, id)
	if err != nil || article.AIHeadline != "Good headline" || !slices.Equal(article.AITags, []string{"grid", "storage"}) {
		t.Errorf("article = %q %v, %v", article.AIHeadline, article.AITags, err)
	}
	if len(llm.headlines)+len(llm.tags) != 0 {
		t.Errorf("unused answers: %+v", llm)
	}
}
