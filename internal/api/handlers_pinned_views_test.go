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

func TestPinnedViewsAPI(t *testing.T) {
	d := db.NewTestDB(t)
	serve := func(c config.Config, auth *api.AuthManager, method, path, body string) (int, string) {
		features := c.Features()
		w := httptest.NewRecorder()
		api.NewRouter(api.RouterDeps{Stream: service.NewStreamService(d).WithFeatures(features), Features: features, Auth: auth}).
			ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	energy := `{"scope":"all","tag":"energy","filter":"unread","sort":"ranked"}`
	if code, _ := serve(config.Config{FeatureAITags: true}, nil, http.MethodGet, "/api/pinned-views", ""); code != http.StatusNotFound {
		t.Errorf("disabled = %d", code)
	}
	on := config.Config{FeatureAITags: true, FeaturePinnedViews: true}
	for _, tc := range []struct {
		method, path, body string
		code               int
		want               string
	}{
		{http.MethodGet, "/api/pinned-views", "", http.StatusOK, `{"views":[]}`},
		{http.MethodPost, "/api/pinned-views", energy, http.StatusOK, `{"views":[{"id":1,"scope":"all","tag":"energy","filter":"unread","sort":"ranked"}]}`},
		{http.MethodPost, "/api/pinned-views", `{"scope":"feed","scope_id":7,"filter":"unread","sort":"ranked"}`, http.StatusNotFound, ""},
		{http.MethodPost, "/api/pinned-views", `{"scope":"all"}`, http.StatusBadRequest, ""},
		{http.MethodPost, "/api/pinned-views", `not json`, http.StatusBadRequest, ""},
		{http.MethodDelete, "/api/pinned-views/1", "", http.StatusOK, `{"views":[]}`},
	} {
		if code, body := serve(on, nil, tc.method, tc.path, tc.body); code != tc.code || !strings.Contains(body, tc.want) {
			t.Errorf("%s %s %s = %d %s, want %d %s", tc.method, tc.path, tc.body, code, body, tc.code, tc.want)
		}
	}
	auth, err := api.NewAuthManager("test-password", "", "test-secret")
	if err != nil {
		t.Fatal(err)
	}
	for method, path := range map[string]string{http.MethodGet: "/api/pinned-views", http.MethodPost: "/api/pinned-views", http.MethodDelete: "/api/pinned-views/1"} {
		if code, _ := serve(on, auth, method, path, energy); code != http.StatusUnauthorized {
			t.Errorf("signed out %s = %d", method, code)
		}
	}
}
