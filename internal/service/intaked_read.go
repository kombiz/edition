package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/feeds"
)

const (
	intakedReadTimeout      = 20 * time.Second
	intakedSearchDefault    = 20
	intakedSearchMax        = 50
	intakedStatsMaxBytes    = 1 << 20
	intakedSearchMaxBytes   = 4 << 20
	intakedRecordMaxBytes   = 4 << 20
	intakedStoredTextMax    = 256 << 10
	intakedSourceSelf       = "edition"
)

// IntakedReader searches and reads documents from intaked without storing them
// in Edition's article stream. Documents Edition sent itself are left out.
type IntakedReader struct {
	db       *db.DB
	endpoint string
	client   *http.Client
}

// NewIntakedReader returns an IntakedReader targeting endpoint.
func NewIntakedReader(d *db.DB, endpoint string) *IntakedReader {
	return &IntakedReader{
		db:       d,
		endpoint: strings.TrimRight(strings.TrimSpace(endpoint), "/"),
		client:   &http.Client{Timeout: intakedReadTimeout, CheckRedirect: refuseExportRedirect},
	}
}

// IntakedSourceCount summarizes one readable source in intaked.
type IntakedSourceCount struct {
	Source    string `json:"source"`
	Count     int64  `json:"count"`
	Estimated bool   `json:"estimated,omitempty"`
}

// IntakedSearchHit is one deduplicated document match from intaked.
type IntakedSearchHit struct {
	DocumentID    string  `json:"document_id"`
	Source        string  `json:"source"`
	Title         string  `json:"title"`
	Snippet       string  `json:"snippet"`
	URL           string  `json:"url,omitempty"`
	IntakedURL    string  `json:"intaked_url"`
	Similarity    float64 `json:"similarity"`
	SnippetSource string  `json:"snippet_source,omitempty"`
}

// IntakedSearchResponse wraps intaked search matches with the resolved mode.
type IntakedSearchResponse struct {
	Query  string             `json:"query"`
	Mode   string             `json:"mode"`
	Source string             `json:"source,omitempty"`
	Items  []IntakedSearchHit `json:"items"`
}

// IntakedDocument is one readable document loaded from intaked on demand.
type IntakedDocument struct {
	DocumentID  string     `json:"document_id"`
	Source      string     `json:"source"`
	Title       string     `json:"title"`
	URL         string     `json:"url,omitempty"`
	Author      string     `json:"author,omitempty"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
	IngestedAt  *time.Time `json:"ingested_at,omitempty"`
	Summary     string     `json:"summary,omitempty"`
	Tags        []string   `json:"tags"`
	Text        string     `json:"text"`
	TextBytes   int        `json:"text_bytes"`
	WordCount   int64      `json:"word_count,omitempty"`
	Truncated   bool       `json:"truncated,omitempty"`
	IntakedURL  string     `json:"intaked_url"`
}

// Sources returns the sources currently held by intaked, excluding Edition's own.
func (r *IntakedReader) Sources(ctx context.Context) ([]IntakedSourceCount, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.endpoint+"/stats", nil)
	if err != nil {
		return nil, ErrUnavailable
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, ErrUnavailable
	}
	var payload struct {
		Success bool `json:"success"`
		Data    struct {
			BySource []struct {
				Source    string `json:"source"`
				Count     int64  `json:"count"`
				Estimated bool   `json:"estimated"`
			} `json:"by_source"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, intakedStatsMaxBytes)).Decode(&payload); err != nil || !payload.Success {
		return nil, ErrUnavailable
	}
	out := make([]IntakedSourceCount, 0, len(payload.Data.BySource))
	for _, entry := range payload.Data.BySource {
		name := strings.TrimSpace(entry.Source)
		if name == "" || entry.Count <= 0 || strings.EqualFold(name, intakedSourceSelf) {
			continue
		}
		out = append(out, IntakedSourceCount{
			Source:    name,
			Count:     entry.Count,
			Estimated: entry.Estimated,
		})
	}
	return out, nil
}

// Search queries intaked and drops Edition-originated documents.
func (r *IntakedReader) Search(ctx context.Context, query, source, mode string, limit int) (*IntakedSearchResponse, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, ErrInvalidInput
	}
	source = strings.TrimSpace(source)
	if strings.EqualFold(source, intakedSourceSelf) {
		return nil, ErrInvalidInput
	}
	explicitMode := strings.ToLower(strings.TrimSpace(mode))
	effectiveMode := explicitMode
	switch explicitMode {
	case "":
		effectiveMode = "hybrid"
	case "hybrid", "keyword", "semantic":
	default:
		return nil, ErrInvalidInput
	}
	if limit < 0 {
		return nil, ErrInvalidInput
	}
	if limit == 0 {
		limit = intakedSearchDefault
	} else if limit > intakedSearchMax {
		limit = intakedSearchMax
	}

	// Over-fetch slightly when searching all sources so dropping Edition-sent
	// rows or duplicate chunks from one document still fills the page.
	fetchLimit := limit
	if source == "" && fetchLimit < intakedSearchMax {
		fetchLimit = min(intakedSearchMax, limit+10)
	}

	rawHits, actualMode, status, err := r.postSearch(ctx, query, source, effectiveMode, fetchLimit)
	if err != nil {
		return nil, err
	}
	// If the caller did not force a mode and intaked has semantic search turned
	// off (HTTP 400 on hybrid), fall back once to keyword.
	if status == http.StatusBadRequest && explicitMode == "" && effectiveMode == "hybrid" {
		rawHits, actualMode, status, err = r.postSearch(ctx, query, source, "keyword", fetchLimit)
		if err != nil {
			return nil, err
		}
	}
	if status != http.StatusOK {
		return nil, ErrUnavailable
	}

	sentIDs, err := r.sentDocumentIDs(ctx)
	if err != nil {
		return nil, err
	}

	items := make([]IntakedSearchHit, 0, min(len(rawHits), limit))
	seen := make(map[string]struct{}, len(rawHits))
	for _, hit := range rawHits {
		id := strings.TrimSpace(hit.DocumentID)
		if id == "" || strings.EqualFold(strings.TrimSpace(hit.Source), intakedSourceSelf) {
			continue
		}
		if _, own := sentIDs[id]; own {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		items = append(items, IntakedSearchHit{
			DocumentID:    id,
			Source:        strings.TrimSpace(hit.Source),
			Title:         cleanIntakedTitle(hit.Title),
			Snippet:       strings.TrimSpace(hit.ChunkText),
			URL:           feeds.SafeHTTPURL(hit.URL),
			IntakedURL:    r.docURL(id),
			Similarity:    hit.Similarity,
			SnippetSource: strings.TrimSpace(hit.SnippetSource),
		})
		if len(items) >= limit {
			break
		}
	}

	if actualMode == "" {
		actualMode = effectiveMode
	}
	return &IntakedSearchResponse{
		Query:  query,
		Mode:   actualMode,
		Source: source,
		Items:  items,
	}, nil
}

type intakedRawSearchHit struct {
	DocumentID    string  `json:"document_id"`
	Source        string  `json:"source"`
	Title         string  `json:"title"`
	ChunkText     string  `json:"chunk_text"`
	URL           string  `json:"url"`
	Similarity    float64 `json:"similarity"`
	SnippetSource string  `json:"snippet_source"`
}

func (r *IntakedReader) postSearch(ctx context.Context, query, source, mode string, limit int) ([]intakedRawSearchHit, string, int, error) {
	reqBody := map[string]any{
		"query": query,
		"limit": limit,
		"mode":  mode,
	}
	if source != "" {
		reqBody["source"] = source
	}
	encoded, err := json.Marshal(reqBody)
	if err != nil {
		return nil, "", 0, ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint+"/search", bytes.NewReader(encoded))
	if err != nil {
		return nil, "", 0, ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, "", 0, ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, "", resp.StatusCode, nil
	}
	var payload struct {
		Success bool `json:"success"`
		Data    struct {
			Mode    string                `json:"mode"`
			Results []intakedRawSearchHit `json:"results"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, intakedSearchMaxBytes)).Decode(&payload); err != nil || !payload.Success {
		return nil, "", 0, ErrUnavailable
	}
	return payload.Data.Results, strings.TrimSpace(payload.Data.Mode), http.StatusOK, nil
}

// GetDocument loads metadata and readable text for one non-Edition intaked document.
func (r *IntakedReader) GetDocument(ctx context.Context, selector string) (*IntakedDocument, error) {
	selector = strings.TrimSpace(selector)
	if !validIntakedSelector(selector) {
		return nil, ErrInvalidInput
	}
	sentIDs, err := r.sentDocumentIDs(ctx)
	if err != nil {
		return nil, err
	}
	if _, own := sentIDs[selector]; own {
		return nil, ErrNotFound
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.endpoint+"/records/"+url.PathEscape(selector)+"/data", nil)
	if err != nil {
		return nil, ErrUnavailable
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return nil, ErrUnavailable
	}

	var payload struct {
		Success bool `json:"success"`
		Data    struct {
			Resolved struct {
				DocumentID string `json:"document_id"`
			} `json:"resolved"`
			SourceCapture struct {
				Source      string     `json:"source"`
				URL         string     `json:"url"`
				Author      string     `json:"author"`
				PublishedAt *time.Time `json:"published_at"`
				IngestedAt  *time.Time `json:"ingested_at"`
			} `json:"source_capture"`
			Normalized struct {
				Title     string `json:"title"`
				TextBytes int    `json:"text_bytes"`
				WordCount int64  `json:"word_count"`
				Preview   string `json:"preview"`
			} `json:"normalized"`
			Enrichment struct {
				Present bool     `json:"present"`
				Summary string   `json:"summary"`
				Tags    []string `json:"tags"`
			} `json:"enrichment"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, intakedRecordMaxBytes)).Decode(&payload); err != nil || !payload.Success {
		return nil, ErrUnavailable
	}

	docID := strings.TrimSpace(payload.Data.Resolved.DocumentID)
	if docID == "" {
		docID = selector
	}
	source := strings.TrimSpace(payload.Data.SourceCapture.Source)
	if strings.EqualFold(source, intakedSourceSelf) {
		return nil, ErrNotFound
	}
	if _, own := sentIDs[docID]; own {
		return nil, ErrNotFound
	}

	text, truncated, ok := r.fetchStoredText(ctx, docID)
	if !ok {
		text = payload.Data.Normalized.Preview
		truncated = payload.Data.Normalized.TextBytes > len(text)
	} else if payload.Data.Normalized.TextBytes > len(text) {
		truncated = true
	}

	tags := payload.Data.Enrichment.Tags
	if tags == nil {
		tags = []string{}
	}

	return &IntakedDocument{
		DocumentID:  docID,
		Source:      source,
		Title:       cleanIntakedTitle(payload.Data.Normalized.Title),
		URL:         feeds.SafeHTTPURL(payload.Data.SourceCapture.URL),
		Author:      strings.TrimSpace(payload.Data.SourceCapture.Author),
		PublishedAt: payload.Data.SourceCapture.PublishedAt,
		IngestedAt:  payload.Data.SourceCapture.IngestedAt,
		Summary:     strings.TrimSpace(payload.Data.Enrichment.Summary),
		Tags:        tags,
		Text:        text,
		TextBytes:   payload.Data.Normalized.TextBytes,
		WordCount:   payload.Data.Normalized.WordCount,
		Truncated:   truncated,
		IntakedURL:  r.docURL(docID),
	}, nil
}

func (r *IntakedReader) fetchStoredText(ctx context.Context, documentID string) (text string, truncated bool, ok bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.endpoint+"/flow/doc/"+url.PathEscape(documentID)+"/download/stored", nil)
	if err != nil {
		return "", false, false
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return "", false, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, intakedStoredTextMax+1))
	if err != nil {
		return "", false, false
	}
	if len(body) > intakedStoredTextMax {
		body = body[:intakedStoredTextMax]
		truncated = true
	}
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Disposition")), "-truncated.") {
		truncated = true
	}
	return string(body), truncated, true
}

func (r *IntakedReader) docURL(documentID string) string {
	return r.endpoint + "/flow/doc/" + url.PathEscape(documentID)
}

func (r *IntakedReader) sentDocumentIDs(ctx context.Context) (map[string]struct{}, error) {
	out := map[string]struct{}{}
	if r.db == nil {
		return out, nil
	}
	rows, err := r.db.Query(ctx, `SELECT DISTINCT document_id FROM story_copy_sends WHERE document_id <> ''`)
	if err != nil {
		return nil, fmt.Errorf("load edition intaked sends: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan edition intaked send: %w", err)
		}
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			out[trimmed] = struct{}{}
		}
	}
	if err := rows.Err(); err != nil && !errors.Is(err, context.Canceled) {
		return nil, fmt.Errorf("iterate edition intaked sends: %w", err)
	}
	return out, nil
}

// cleanIntakedTitle hides blank titles and bare Bluesky DID account IDs, matching
// intaked's own /flow title hygiene.
func cleanIntakedTitle(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if (strings.HasPrefix(trimmed, "did:plc:") || strings.HasPrefix(trimmed, "did:web:")) &&
		!strings.ContainsFunc(trimmed, unicode.IsSpace) {
		return ""
	}
	return trimmed
}

func validIntakedSelector(selector string) bool {
	if selector == "" || len(selector) > 256 || selector == "." || selector == ".." {
		return false
	}
	if strings.Contains(selector, "/") || strings.Contains(selector, "\\") || strings.Contains(selector, "..") {
		return false
	}
	return !strings.ContainsFunc(selector, func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r)
	})
}
