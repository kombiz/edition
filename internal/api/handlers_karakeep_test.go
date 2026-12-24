package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/obra/edition/internal/api"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/service"
)

func TestKarakeepNotesRoute(t *testing.T) {
	d := db.NewTestDB(t)
	deps := api.RouterDeps{Stream: service.NewStreamService(d)}
	get := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		api.NewRouter(deps).ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	if got := get("/api/karakeep/articles/1"); got.Code != http.StatusNotFound {
		t.Fatalf("disabled route status = %d", got.Code)
	}

	deps.KarakeepNotes = service.NewKarakeepNotesReader(d, "https://karakeep.example", "test-key")
	got := get("/api/karakeep/articles/1")
	if got.Code != http.StatusOK || got.Body.String() != "{\"note\":\"\",\"tags\":[],\"highlights\":[]}\n" {
		t.Fatalf("page outside Karakeep = %d %s", got.Code, got.Body)
	}
	if got.Header().Get("Cache-Control") != "no-store" || got.Header().Get("Vary") != "*" {
		t.Errorf("notes can be cached: %v", got.Header())
	}
	if got := get("/api/karakeep/articles/zero"); got.Code != http.StatusBadRequest {
		t.Errorf("invalid ID status = %d", got.Code)
	}

	var err error
	if deps.Auth, err = api.NewAuthManager("test-password", "", "test-secret"); err != nil {
		t.Fatal(err)
	}
	if got := get("/api/karakeep/articles/1"); got.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated status = %d", got.Code)
	}
}
