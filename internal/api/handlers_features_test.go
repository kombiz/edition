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

func TestOptionalRoutesAndSort(t *testing.T) {
	d := db.NewTestDB(t)
	deps := api.RouterDeps{Stream: service.NewStreamService(d)}
	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		api.NewRouter(deps).ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w
	}
	get := func(path string) *httptest.ResponseRecorder { return call(http.MethodGet, path, "") }
	seen := func() *httptest.ResponseRecorder {
		return call(http.MethodPost, "/api/stories/cluster/1/updates/seen", `{"through":"2026-01-01T00:00:00Z"}`)
	}

	if got := get("/api/weekly-briefing"); got.Code != http.StatusNotFound {
		t.Fatalf("disabled weekly briefing status = %d", got.Code)
	}
	if got := get("/api/subject-follows"); got.Code != http.StatusNotFound {
		t.Fatalf("disabled subject follows route status = %d", got.Code)
	}
	if got := get("/api/tracked"); got.Code != http.StatusNotFound {
		t.Fatalf("disabled archive status = %d", got.Code)
	}
	if got := get("/api/features"); got.Code != http.StatusOK ||
		got.Body.String() != "{\"list_view\":false,\"story_copies\":false,\"intaked\":false,\"intaked_read\":false,\"weekly_briefing\":false,\"tag_taxonomy\":false,\"subject_follows\":false,\"followed_updates\":false,\"tracked_updates\":false,\"story_graph\":false,\"ai_headlines\":false,\"ai_tags\":false,\"personal_tags\":false,\"pinned_views\":false,\"social_brief\":false,\"social_most_shared\":false,\"story_archive\":false,\"story_archive_full_text\":false,\"exporters\":[],\"karakeep_mode\":\"\",\"karakeep_archive_read\":false,\"karakeep_notes\":false}\n" {
		t.Fatalf("disabled features = %d %s", got.Code, got.Body)
	}
	if fallback, normal := get("/api/stream?scope=social&sort=shares&window=invalid"), get("/api/stream?scope=social"); fallback.Code != http.StatusOK || fallback.Body.String() != normal.Body.String() {
		t.Fatalf("disabled share sort should return the default stream: %d %s", fallback.Code, fallback.Body)
	}
	deps.Features = config.Config{FeatureStoryArchive: true, FeatureSocialMostShared: true}.Features()
	deps.Archive = service.NewArchiveService(d, service.ArchiveConfig{})
	if got := get("/api/tracked"); got.Code != http.StatusOK {
		t.Fatalf("enabled archive status = %d", got.Code)
	}
	if got := get("/api/stream?scope=social&sort=shares&window=invalid"); got.Code != http.StatusBadRequest {
		t.Fatalf("enabled share sort should validate its window, status = %d", got.Code)
	}
	if got := seen(); got.Code != http.StatusNotFound {
		t.Fatalf("disabled updates route status = %d", got.Code)
	}
	deps.Features.TrackedUpdates = true
	if got := seen(); got.Code != http.StatusNotFound {
		t.Fatalf("acknowledging an untracked story status = %d", got.Code)
	}
	deps.Features.SubjectFollows = true
	deps.Stream = deps.Stream.WithFeatures(config.Features{SubjectFollows: true, AITags: true})
	if got := call(http.MethodPut, "/api/subject-follows/tag/grid-storage", ""); got.Code != http.StatusNoContent {
		t.Fatalf("follow tag status = %d", got.Code)
	}
	if got := get("/api/subject-follows"); got.Code != http.StatusOK ||
		got.Body.String() != "{\"topics\":[],\"tags\":[\"grid-storage\"]}\n" {
		t.Fatalf("subject follows = %d %s", got.Code, got.Body)
	}
	deps.Features.WeeklyBriefing = true
	if got := get("/api/weekly-briefing"); got.Code != http.StatusOK || got.Body.String() != "{\"stories\":[]}\n" {
		t.Fatalf("empty weekly briefing = %d %s", got.Code, got.Body)
	}
	var err error
	deps.Auth, err = api.NewAuthManager("test-password", "", "test-secret")
	if err != nil {
		t.Fatal(err)
	}
	if got := get("/api/weekly-briefing"); got.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated weekly briefing status = %d", got.Code)
	}
	if got := get("/api/features"); got.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated features status = %d", got.Code)
	}
	if got := seen(); got.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated updates status = %d", got.Code)
	}
	if got := call(http.MethodDelete, "/api/subject-follows/tag/grid-storage", ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated unfollow status = %d", got.Code)
	}

}
