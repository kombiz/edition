package api_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/obra/edition/internal/api"
	"github.com/obra/edition/internal/config"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/service"
)

func TestPersonalTagsAPI(t *testing.T) {
	d := db.NewTestDB(t)
	for _, sql := range []string{
		`INSERT INTO feeds (id, kind, url, title) VALUES (50, 'rss', 'https://feed.example/rss', 'Feed')`,
		`INSERT INTO articles (id, feed_id, guid, url, title, published_at) VALUES (60, 50, 'g', 'https://feed.example/a', 'Pilot', '2026-12-20T10:00:00.000000000Z')`,
	} {
		if _, err := d.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	serve := func(c config.Config, method, path string) (int, string) {
		features := c.Features()
		w := httptest.NewRecorder()
		api.NewRouter(api.RouterDeps{Stream: service.NewStreamService(d).WithFeatures(features), Features: features}).
			ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader("")))
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	// Personal tags need tags to be on at all.
	for _, off := range []config.Config{{FeatureAITags: true}, {FeaturePersonalTags: true}} {
		if code, _ := serve(off, http.MethodPut, "/api/stories/article/60/tags/boats"); code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
			t.Errorf("disabled = %d", code)
		}
	}
	on := config.Config{FeatureAITags: true, FeaturePersonalTags: true}
	for _, tc := range []struct {
		method, path string
		code         int
		body         string
	}{
		{http.MethodPut, "/api/stories/article/60/tags/Boat%20trip", http.StatusOK, `{"my_tags":["boat-trip"]}`},
		{http.MethodGet, "/api/tags", http.StatusOK, `"mine":[{"tag":"boat-trip","count":1}]`},
		{http.MethodGet, "/api/stream?scope=all&filter=all&tag=boat-trip", http.StatusOK, `"my_tags":["boat-trip"]`},
		{http.MethodDelete, "/api/stories/article/60/tags/boat-trip", http.StatusOK, `{"my_tags":[]}`},
		{http.MethodGet, "/api/tags", http.StatusOK, `"mine":[]`},
		{http.MethodPut, "/api/stories/article/60/tags/%21", http.StatusBadRequest, ""},
		{http.MethodPut, "/api/stories/article/61/tags/boats", http.StatusNotFound, ""},
	} {
		if code, body := serve(on, tc.method, tc.path); code != tc.code || !strings.Contains(body, tc.body) {
			t.Errorf("%s %s = %d %s, want %d %s", tc.method, tc.path, code, body, tc.code, tc.body)
		}
	}
}
