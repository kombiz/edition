package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/service"
)

func seedSentCopy(t *testing.T, d *db.DB, docID string) {
	t.Helper()
	execSeed(t, d, `INSERT INTO story_copies (id, kind, target_id, version, title, evidence_hash, created_at)
		VALUES (1, 'article', 10, 1, 'Sent story', 'abcdef0123456789', '2026-12-23T00:00:00Z')`)
	execSeed(t, d, `INSERT INTO story_copy_sends (copy_id, document_id, error, partly_searchable, updated_at)
		VALUES (1, ?, '', 0, '2026-12-23T00:00:00Z')`, docID)
}

func TestIntakedReaderSourcesExcludesEdition(t *testing.T) {
	d := db.NewTestDB(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/stats" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"data":{"by_source":[
			{"source":"twitter","count":1651889,"estimated":true},
			{"source":"notes","count":1691,"estimated":false},
			{"source":"edition","count":1,"estimated":false},
			{"source":"empty","count":0,"estimated":false}
		]}}`))
	}))
	defer srv.Close()

	reader := service.NewIntakedReader(d, srv.URL)
	sources, err := reader.Sources(context.Background())
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	if len(sources) != 2 || sources[0].Source != "twitter" || !sources[0].Estimated || sources[1].Source != "notes" || sources[1].Count != 1691 {
		t.Fatalf("sources = %+v", sources)
	}
}

func TestIntakedReaderSearchFiltersEditionAndDedupes(t *testing.T) {
	d := db.NewTestDB(t)
	seedSentCopy(t, d, "doc-sent-by-edition")

	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/search" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode search body: %v", err)
		}
		_, _ = w.Write([]byte(`{"success":true,"data":{"mode":"hybrid","results":[
			{"document_id":"doc-ed","source":"edition","title":"Own copy","chunk_text":"Skip me","url":"https://example.com/1","similarity":0.99,"snippet_source":"keyword"},
			{"document_id":"doc-sent-by-edition","source":"karakeep","title":"Merged own copy","chunk_text":"Skip merged","url":"https://example.com/2","similarity":0.95,"snippet_source":"keyword"},
			{"document_id":"doc-note-1","source":"notes","title":"Grid study","chunk_text":"First chunk","url":"https://example.com/note","similarity":0.91,"snippet_source":"hybrid"},
			{"document_id":"doc-note-1","source":"notes","title":"Grid study","chunk_text":"Duplicate chunk","url":"https://example.com/note","similarity":0.82,"snippet_source":"semantic"},
			{"document_id":"doc-bsky","source":"bluesky","title":"did:plc:abc123","chunk_text":"Short post","url":"javascript:alert(1)","similarity":0.70,"snippet_source":"keyword"}
		]}}`))
	}))
	defer srv.Close()

	reader := service.NewIntakedReader(d, srv.URL)
	resp, err := reader.Search(context.Background(), "grid storage", "", "", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotBody["query"] != "grid storage" || gotBody["mode"] != "hybrid" {
		t.Fatalf("sent body = %+v", gotBody)
	}
	if _, hasSource := gotBody["source"]; hasSource {
		t.Fatalf("all-sources query should omit source, got %+v", gotBody)
	}
	if len(resp.Items) != 2 {
		t.Fatalf("items = %+v, want 2", resp.Items)
	}
	if resp.Items[0].DocumentID != "doc-note-1" || resp.Items[0].Snippet != "First chunk" || resp.Items[0].URL != "https://example.com/note" {
		t.Fatalf("first item = %+v", resp.Items[0])
	}
	if resp.Items[0].IntakedURL != srv.URL+"/flow/doc/doc-note-1" {
		t.Fatalf("intaked_url = %q", resp.Items[0].IntakedURL)
	}
	if resp.Items[1].DocumentID != "doc-bsky" || resp.Items[1].Title != "" || resp.Items[1].URL != "" {
		t.Fatalf("second item should hide DID title and unsafe url: %+v", resp.Items[1])
	}

	// Reading intaked never inserts into Edition's articles/Unread stream.
	var articleCount int
	if err := d.QueryRow(context.Background(), `SELECT COUNT(*) FROM articles`).Scan(&articleCount); err != nil {
		t.Fatal(err)
	}
	if articleCount != 0 {
		t.Fatalf("articles count = %d, want 0", articleCount)
	}
}

func TestIntakedReaderSearchValidationAndKeywordFallback(t *testing.T) {
	d := db.NewTestDB(t)
	var modes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Mode string `json:"mode"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		modes = append(modes, body.Mode)
		if body.Mode != "keyword" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"semantic search is disabled"}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"data":{"mode":"keyword","results":[]}}`))
	}))
	defer srv.Close()

	reader := service.NewIntakedReader(d, srv.URL)
	for _, tc := range []struct {
		name   string
		query  string
		source string
		mode   string
		limit  int
	}{
		{"blank query", "   ", "", "", 10},
		{"edition source", "grid", "edition", "", 10},
		{"Edition source case", "grid", "Edition", "", 10},
		{"bad mode", "grid", "", "fuzzy", 10},
		{"negative limit", "grid", "", "", -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := reader.Search(context.Background(), tc.query, tc.source, tc.mode, tc.limit); !errors.Is(err, service.ErrInvalidInput) {
				t.Fatalf("err = %v, want ErrInvalidInput", err)
			}
		})
	}

	// Default mode falls back cleanly to keyword when semantic is off.
	resp, err := reader.Search(context.Background(), "grid", "notes", "", 5)
	if err != nil {
		t.Fatalf("default mode fallback err = %v", err)
	}
	if resp.Mode != "keyword" || len(modes) != 2 || modes[0] != "hybrid" || modes[1] != "keyword" {
		t.Fatalf("fallback modes = %v, resp.Mode = %q", modes, resp.Mode)
	}

	// Explicit semantic stays honest instead of silently downgrading.
	if _, err := reader.Search(context.Background(), "grid", "notes", "semantic", 5); !errors.Is(err, service.ErrUnavailable) {
		t.Fatalf("explicit semantic err = %v, want ErrUnavailable", err)
	}
}

func TestIntakedReaderGetDocumentAndExclusions(t *testing.T) {
	d := db.NewTestDB(t)
	seedSentCopy(t, d, "doc-sent-by-edition")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/records/doc-note-1/data":
			_, _ = w.Write([]byte(`{"success":true,"data":{
				"resolved":{"document_id":"doc-note-1"},
				"source_capture":{"source":"notes","url":"https://example.com/note","author":"Sam","published_at":"2026-12-20T12:00:00Z","ingested_at":"2026-12-21T01:00:00Z"},
				"normalized":{"title":"Grid study","text_bytes":42,"word_count":8,"preview":"Short preview"},
				"enrichment":{"present":true,"summary":"Key takeaway","tags":["grid","storage"]}
			}}`))
		case "/flow/doc/doc-note-1/download/stored":
			w.Header().Set("Content-Disposition", `attachment; filename="grid-study-intaked-truncated.txt"`)
			_, _ = w.Write([]byte("Full stored text from intaked."))
		case "/records/doc-preview-only/data":
			_, _ = w.Write([]byte(`{"success":true,"data":{
				"resolved":{"document_id":"doc-preview-only"},
				"source_capture":{"source":"perplexity","url":"javascript:bad","author":"","ingested_at":"2026-12-21T01:00:00Z"},
				"normalized":{"title":"Fallback doc","text_bytes":500,"word_count":80,"preview":"Preview text only"},
				"enrichment":{"present":false}
			}}`))
		case "/flow/doc/doc-preview-only/download/stored":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/records/doc-edition/data":
			_, _ = w.Write([]byte(`{"success":true,"data":{
				"resolved":{"document_id":"doc-edition"},
				"source_capture":{"source":"edition"},
				"normalized":{"title":"Sent copy","text_bytes":10,"preview":"Hidden"}
			}}`))
		case "/records/alias-to-sent/data":
			_, _ = w.Write([]byte(`{"success":true,"data":{
				"resolved":{"document_id":"doc-sent-by-edition"},
				"source_capture":{"source":"karakeep"},
				"normalized":{"title":"Merged copy","text_bytes":10,"preview":"Hidden"}
			}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	reader := service.NewIntakedReader(d, srv.URL)

	doc, err := reader.GetDocument(context.Background(), "doc-note-1")
	if err != nil {
		t.Fatalf("GetDocument: %v", err)
	}
	if doc.Title != "Grid study" || doc.Text != "Full stored text from intaked." || !doc.Truncated || doc.Summary != "Key takeaway" || len(doc.Tags) != 2 || doc.Author != "Sam" {
		t.Fatalf("doc = %+v", doc)
	}

	fallbackDoc, err := reader.GetDocument(context.Background(), "doc-preview-only")
	if err != nil {
		t.Fatalf("fallback GetDocument: %v", err)
	}
	if fallbackDoc.Text != "Preview text only" || !fallbackDoc.Truncated || fallbackDoc.URL != "" || fallbackDoc.Tags == nil {
		t.Fatalf("fallbackDoc = %+v", fallbackDoc)
	}

	for _, excluded := range []string{"doc-sent-by-edition", "doc-edition", "alias-to-sent", "missing-id"} {
		if _, err := reader.GetDocument(context.Background(), excluded); !errors.Is(err, service.ErrNotFound) {
			t.Errorf("GetDocument(%q) err = %v, want ErrNotFound", excluded, err)
		}
	}
	for _, invalid := range []string{"", "../secret", "a/b", "has space"} {
		if _, err := reader.GetDocument(context.Background(), invalid); !errors.Is(err, service.ErrInvalidInput) {
			t.Errorf("GetDocument(%q) err = %v, want ErrInvalidInput", invalid, err)
		}
	}
}
