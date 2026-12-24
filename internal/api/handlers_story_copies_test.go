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
	if got := call(http.MethodPost, "/api/copies/1/send"); got.Code != http.StatusNotFound && got.Code != http.StatusMethodNotAllowed {
		t.Fatalf("disabled send = %d %s", got.Code, got.Body)
	}
	up := false
	intaked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodDelete {
			_, _ = w.Write([]byte(`{"success":true,"data":{"document_id":"doc-1","status":"deleted"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"data":{"document_id":"doc-1","status":"created"}}`))
	}))
	defer intaked.Close()
	deps.Intaked = service.NewIntakedSender(d, deps.StoryCopies, intaked.URL, "test-key")
	if got := call(http.MethodGet, "/api/copies/1"); !strings.Contains(got.Body.String(), `"sent":null`) {
		t.Errorf("unsent copy = %s", got.Body)
	}
	if got := call(http.MethodPost, "/api/copies/1/send"); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"error":"Intaked refused`) {
		t.Errorf("refused send = %d %s", got.Code, got.Body)
	}
	up = true
	link := `"url":"` + intaked.URL + `/flow/doc/doc-1"`
	if got := call(http.MethodPost, "/api/copies/1/send"); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), link) {
		t.Errorf("send = %d %s", got.Code, got.Body)
	}
	for method, path := range map[string]string{http.MethodGet: "/api/copies/1", http.MethodPost: "/api/stories/article/60/copies"} {
		if got := call(method, path); !strings.Contains(got.Body.String(), link) {
			t.Errorf("%s %s lost the send: %s", method, path, got.Body)
		}
	}
	// Saving a newer copy of the same story reports that an older copy is in intaked,
	// and sending it updates the existing document.
	if _, err := d.Exec(t.Context(), `UPDATE articles SET content_text = 'It held 14% overnight.' WHERE id = 60`); err != nil {
		t.Fatal(err)
	}
	if got := call(http.MethodPost, "/api/stories/article/60/copies"); got.Code != http.StatusCreated || !strings.Contains(got.Body.String(), link) || !strings.Contains(got.Body.String(), `"older_in_intaked":true`) {
		t.Errorf("save v2 = %d %s", got.Code, got.Body)
	}
	if got := call(http.MethodPost, "/api/copies/2/send"); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), link) || strings.Contains(got.Body.String(), `"older_in_intaked":true`) {
		t.Errorf("update send v2 = %d %s", got.Code, got.Body)
	}
	if got := call(http.MethodGet, "/api/copies/1"); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"newer_in_intaked":true`) {
		t.Errorf("v1 after v2 update = %d %s", got.Code, got.Body)
	}
	if got := call(http.MethodDelete, "/api/copies/2/send"); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"sent":null`) {
		t.Errorf("remove send v2 = %d %s", got.Code, got.Body)
	}
	if got := call(http.MethodGet, "/api/copies/2"); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"sent":null`) {
		t.Errorf("v2 after remove = %d %s", got.Code, got.Body)
	}
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{http.MethodPost, "/api/copies/999/send", http.StatusNotFound},
		{http.MethodDelete, "/api/copies/999/send", http.StatusNotFound},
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
