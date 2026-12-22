package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/obra/edition/internal/api"
	"github.com/obra/edition/internal/config"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/service"
)

func TestStoryCopiesAPI(t *testing.T) {
	d := db.NewTestDB(t)
	for _, sql := range []string{
		`INSERT INTO feeds (id, kind, url, title) VALUES (50, 'rss', 'https://feed.example/rss', 'Feed')`,
		`INSERT INTO articles (id, feed_id, guid, url, title, content_text, published_at) VALUES (60, 50, 'g', 'https://feed.example/a', 'Pilot', 'It held 11% overnight.', '2026-12-20T10:00:00.000000000Z')`,
	} {
		if _, err := d.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	deps := api.RouterDeps{Stream: service.NewStreamService(d), StoryCopies: service.NewStoryCopyService(d, config.Features{})}
	call := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		api.NewRouter(deps).ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader("")))
		return w
	}
	if got := call(http.MethodPost, "/api/stories/article/60/copies"); got.Code != http.StatusNotFound && got.Code != http.StatusMethodNotAllowed {
		t.Fatalf("disabled save = %d %s", got.Code, got.Body)
	}

	deps.Features = config.Config{FeatureStoryCopies: true, FeatureStoryArchive: true}.Features()
	for i, want := range []int{http.StatusCreated, http.StatusOK} {
		if got := call(http.MethodPost, "/api/stories/article/60/copies"); got.Code != want {
			t.Fatalf("save %d = %d %s, want %d", i+1, got.Code, got.Body, want)
		}
	}
	var list struct {
		Items []service.StoryCopySummary `json:"items"`
	}
	for query, want := range map[string]int{"": 1, "?q=11%25+overnight": 1, "?q=nowhere": 0} {
		got := call(http.MethodGet, "/api/copies"+query)
		if err := json.Unmarshal(got.Body.Bytes(), &list); err != nil || got.Code != http.StatusOK || list.Items == nil || len(list.Items) != want {
			t.Errorf("list %q = %d %s, want %d items", query, got.Code, got.Body, want)
		}
	}
	if got := call(http.MethodGet, "/api/copies/1"); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"kept":"feed"`) {
		t.Errorf("get = %d %s", got.Code, got.Body)
	}
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{http.MethodPost, "/api/stories/topic/1/copies", http.StatusBadRequest},
		{http.MethodPost, "/api/stories/cluster/999/copies", http.StatusNotFound},
		{http.MethodDelete, "/api/copies/1", http.StatusNoContent},
		{http.MethodDelete, "/api/copies/1", http.StatusNotFound},
		{http.MethodGet, "/api/copies/1", http.StatusNotFound},
	} {
		if got := call(tc.method, tc.path); got.Code != tc.want {
			t.Errorf("%s %s = %d %s, want %d", tc.method, tc.path, got.Code, got.Body, tc.want)
		}
	}
}
