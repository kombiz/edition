package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/obra/edition/internal/api"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/service"
)

func TestIntakedReadRoutes(t *testing.T) {
	d := db.NewTestDB(t)

	// Disabled routes return 404.
	disabled := api.NewRouter(api.RouterDeps{Stream: service.NewStreamService(d)})
	for _, path := range []string{"/api/intaked/sources", "/api/intaked/search?q=grid", "/api/intaked/documents/doc-1"} {
		w := httptest.NewRecorder()
		disabled.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusNotFound {
			t.Fatalf("disabled GET %s = %d, want 404", path, w.Code)
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/stats":
			_, _ = w.Write([]byte(`{"success":true,"data":{"by_source":[{"source":"notes","count":3,"estimated":false},{"source":"edition","count":1,"estimated":false}]}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/search":
			_, _ = w.Write([]byte(`{"success":true,"data":{"mode":"hybrid","results":[{"document_id":"doc-1","source":"notes","title":"Battery note","chunk_text":"Storage details","similarity":0.9}]}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/records/doc-1/data":
			_, _ = w.Write([]byte(`{"success":true,"data":{"resolved":{"document_id":"doc-1"},"source_capture":{"source":"notes","ingested_at":"2026-12-23T00:00:00Z"},"normalized":{"title":"Battery note","text_bytes":15,"preview":"Storage details"},"enrichment":{"present":false}}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/flow/doc/doc-1/download/stored":
			_, _ = w.Write([]byte("Storage details"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	reader := service.NewIntakedReader(d, srv.URL)
	router := api.NewRouter(api.RouterDeps{
		Stream:        service.NewStreamService(d),
		IntakedReader: reader,
	})

	// Sources
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/intaked/sources", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/intaked/sources = %d %s", w.Code, w.Body.String())
	}
	var sourcesResp struct {
		Sources []service.IntakedSourceCount `json:"sources"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &sourcesResp); err != nil || len(sourcesResp.Sources) != 1 || sourcesResp.Sources[0].Source != "notes" {
		t.Fatalf("sourcesResp = %+v, err = %v", sourcesResp, err)
	}

	// Search
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/intaked/search?q=battery&source=notes", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/intaked/search = %d %s", w.Code, w.Body.String())
	}
	var searchResp service.IntakedSearchResponse
	if err := json.Unmarshal(w.Body.Bytes(), &searchResp); err != nil || len(searchResp.Items) != 1 || searchResp.Items[0].DocumentID != "doc-1" {
		t.Fatalf("searchResp = %+v, err = %v", searchResp, err)
	}

	// Bad limit and edition source rejected
	for _, path := range []string{"/api/intaked/search?q=battery&limit=abc", "/api/intaked/search?q=battery&source=edition", "/api/intaked/search"} {
		w = httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("GET %s = %d, want 400", path, w.Code)
		}
	}

	// Document read
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/intaked/documents/doc-1", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/intaked/documents/doc-1 = %d %s", w.Code, w.Body.String())
	}
	var docResp struct {
		Document service.IntakedDocument `json:"document"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &docResp); err != nil || docResp.Document.Text != "Storage details" {
		t.Fatalf("docResp = %+v, err = %v", docResp, err)
	}

	// Auth required when auth is enabled
	auth, err := api.NewAuthManager("test-password", "", "test-secret")
	if err != nil {
		t.Fatal(err)
	}
	authed := api.NewRouter(api.RouterDeps{
		Auth:          auth,
		Stream:        service.NewStreamService(d),
		IntakedReader: reader,
	})
	for _, path := range []string{"/api/intaked/sources", "/api/intaked/search?q=battery", "/api/intaked/documents/doc-1"} {
		w = httptest.NewRecorder()
		authed.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("unauthed GET %s = %d, want 401", path, w.Code)
		}
	}
}
