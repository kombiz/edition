package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/obra/edition/internal/config"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/jobs"
	"github.com/obra/edition/internal/service"
)

type appEnrichmentLLM struct {
	calls int
}

func (l *appEnrichmentLLM) GenerateJSON(_ context.Context, _, _, _ string, out any) error {
	l.calls++
	return json.Unmarshal([]byte(`{"headline":"Fixture AI headline"}`), out)
}

func TestHydrationOnlyQueuesEnrichmentWhenEnabledAndReady(t *testing.T) {
	articleServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, appSavedPage())
	}))
	defer articleServer.Close()

	for _, test := range []struct {
		name, wantHeadline string
		enabled, ready     bool
		wantEndpoint       int
	}{
		{name: "flags off", ready: true, wantEndpoint: http.StatusNotFound},
		{name: "no model", enabled: true, wantEndpoint: http.StatusServiceUnavailable},
		{name: "text generation only", enabled: true, ready: true, wantHeadline: "Fixture AI headline", wantEndpoint: http.StatusAccepted},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			d := db.NewTestDB(t)
			llm := &appEnrichmentLLM{}
			opts := []Option{WithDB(d)}
			if test.ready {
				opts = append(opts, WithLunaRouteClients(nil, nil, llm))
			}
			app, err := New(ctx, config.Config{
				Password: "enrichment-test-password", APIToken: "ed_enrichment_test",
				SessionSecret: "test-enrichment-session-secret", FeatureAIHeadlines: test.enabled,
				AllowPrivateFeeds: true, LLMModel: "test-model", Timezone: "UTC",
			}, opts...)
			if err != nil {
				t.Fatal(err)
			}
			var id int64
			if err := d.WriteQueryRow(ctx, `INSERT INTO feeds (url, title) VALUES (?, 'Fixture') RETURNING id`, articleServer.URL+"/feed").Scan(&id); err != nil {
				t.Fatal(err)
			}
			if err := d.WriteQueryRow(ctx, `
				INSERT INTO articles (feed_id, guid, url, title, published_at) VALUES (?, 'item', ?, 'Source headline', ?) RETURNING id`,
				id, articleServer.URL+"/story", db.Now()).Scan(&id); err != nil {
				t.Fatal(err)
			}
			if err := app.Queue.Enqueue(ctx, jobs.KindHydrate, "", articlePayload{ArticleID: id}); err != nil {
				t.Fatal(err)
			}
			if worked, err := app.Queue.RunOnce(ctx); !worked || err != nil {
				t.Fatalf("hydrate job = %v, %v", worked, err)
			}
			wantWork := test.enabled && test.ready
			if worked, err := app.Queue.RunOnce(ctx); worked != wantWork || err != nil {
				t.Fatalf("enrichment work = %v, %v, want work %v", worked, err, wantWork)
			}
			article, err := app.Stream.GetArticle(ctx, id)
			if err != nil || article.AIHeadline != test.wantHeadline || len(article.AITags) != 0 {
				t.Fatalf("article response = %+v, %v", article, err)
			}
			if got := llm.calls > 0; got != wantWork {
				t.Fatalf("generation called = %v, want %v", got, wantWork)
			}

			path := fmt.Sprintf("/api/stories/article/%d/enrich", id)
			req := httptest.NewRequest(http.MethodPost, path, nil)
			if test.enabled {
				w := httptest.NewRecorder()
				app.Handler.ServeHTTP(w, req)
				if w.Code != http.StatusUnauthorized {
					t.Fatalf("unauthenticated enrichment returned %d", w.Code)
				}
			}
			req.Header.Set("Authorization", "Bearer ed_enrichment_test")
			w := httptest.NewRecorder()
			app.Handler.ServeHTTP(w, req)
			if w.Code != test.wantEndpoint {
				t.Fatalf("enrichment endpoint = %d %s, want %d", w.Code, w.Body, test.wantEndpoint)
			}
			var jobsCount int
			if err := d.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = ?`, service.JobKindEnrichStory).Scan(&jobsCount); err != nil {
				t.Fatal(err)
			}
			if wantWork && jobsCount != 2 || !wantWork && jobsCount != 0 {
				t.Fatalf("enrichment jobs = %d, ready and enabled = %v", jobsCount, wantWork)
			}
		})
	}
}
