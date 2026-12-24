package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/obra/edition/internal/feeds"
	"github.com/obra/edition/internal/model"
)

type StoryLink struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// SourceConnection is a directed link between two articles in a story.
type SourceConnection struct {
	From StoryLink `json:"from"`
	To   StoryLink `json:"to"`
}

// StoryBundle is the shared dossier sent to every story exporter.
type StoryBundle struct {
	model.StoryMarkdown
	AITags            []string           `json:"ai_tags,omitempty"`
	Tags              []string           `json:"tags,omitempty"`
	Sources           []StoryLink        `json:"sources"`
	SocialVoices      []StoryLink        `json:"social_voices"`
	RelatedCoverage   []StoryLink        `json:"related_coverage"`
	SourceConnections []SourceConnection `json:"source_connections,omitempty"`
}

// karakeepStoryTag marks every bookmark Edition tags in Karakeep.
const karakeepStoryTag = "edition-story"

func (b StoryBundle) exportTags() []string {
	tags := []string{karakeepStoryTag}
	for _, topic := range b.Topics {
		tags = append(tags, slugifyArchiveTitle(topic))
	}
	tags = append(tags, b.AITags...)
	slices.Sort(tags)
	return slices.Compact(tags)
}

// ExporterState records successful deliveries and remote objects already created.
// The dossier and list IDs live in dedicated tracked_stories columns.
type ExporterState struct {
	ContentHash string                  `json:"content_hash,omitempty"`
	Mode        string                  `json:"mode,omitempty"`
	Tags        string                  `json:"tags,omitempty"`
	LinkStates  map[string]bookmarkLink `json:"links,omitempty"`
	BookmarkID  string                  `json:"-"`
	ListID      string                  `json:"-"`
}

type bookmarkLink struct {
	ID       string `json:"id"`
	Attached bool   `json:"attached,omitempty"`
	Tags     string `json:"tags,omitempty"`
}

// StoryExporter returns progress even on error so the next sync can resume.
type StoryExporter interface {
	Name() string
	Sync(ctx context.Context, bundle StoryBundle, state ExporterState) (ExporterState, error)
}

type MarkdownExporter struct {
	dir string
}

func (MarkdownExporter) Name() string { return "markdown" }

func (e MarkdownExporter) Sync(ctx context.Context, bundle StoryBundle, state ExporterState) (ExporterState, error) {
	if err := ctx.Err(); err != nil {
		return state, err
	}
	path := filepath.Join(e.dir, filepath.Base(bundle.Filename))
	if state.ContentHash == bundle.ContentHash {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return state, nil
		}
	}
	state.ContentHash = ""
	if err := writeFileAtomic(path, []byte(bundle.Markdown)); err != nil {
		return state, err
	}
	state.ContentHash = bundle.ContentHash
	return state, nil
}

type WebhookExporter struct {
	endpoint string
	secret   string
	client   *http.Client
}

func newWebhookExporter(endpoint, secret string, allowPrivate bool) WebhookExporter {
	client := feeds.NewSafeHTTPClient(30*time.Second, allowPrivate)
	// The receiver is explicitly configured. Keep dossiers and signatures
	// at that endpoint, even when it replies with a redirect.
	client.CheckRedirect = refuseExportRedirect
	return WebhookExporter{endpoint: endpoint, secret: secret, client: client}
}

func (WebhookExporter) Name() string { return "webhook" }

func (e WebhookExporter) Sync(ctx context.Context, bundle StoryBundle, state ExporterState) (ExporterState, error) {
	if state.ContentHash == bundle.ContentHash {
		return state, nil
	}
	body, err := json.Marshal(bundle)
	if err != nil {
		return state, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, bytes.NewReader(body))
	if err != nil {
		return state, errors.New("invalid webhook endpoint")
	}
	req.Header.Set("Content-Type", "application/json")
	if e.secret != "" {
		mac := hmac.New(sha256.New, []byte(e.secret))
		mac.Write(body)
		req.Header.Set("X-Edition-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	resp, err := e.client.Do(req)
	if err != nil {
		// Transport errors can contain the configured URL and its query string.
		return state, fmt.Errorf("delivery failed: %w", exportRequestCause(err))
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return state, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	state.ContentHash = bundle.ContentHash
	return state, nil
}

func refuseExportRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

func exportRequestCause(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return errors.New("connection failed")
	}
}

const karakeepLinkLimit = 24

type KarakeepExporter struct {
	endpoint string
	apiKey   string
	mode     string
	client   *http.Client
}

func newKarakeepExporter(endpoint, apiKey, mode string) KarakeepExporter {
	if mode != "list" {
		mode = "note"
	}
	return KarakeepExporter{
		endpoint: endpoint,
		apiKey:   apiKey,
		mode:     mode,
		client:   &http.Client{Timeout: 30 * time.Second, CheckRedirect: refuseExportRedirect},
	}
}

func (KarakeepExporter) Name() string { return "karakeep" }

func (e KarakeepExporter) Sync(ctx context.Context, bundle StoryBundle, state ExporterState) (ExporterState, error) {
	if state.ContentHash == bundle.ContentHash && state.Mode == e.mode {
		return state, nil
	}
	state.ContentHash = ""

	oldBookmark := state.BookmarkID
	var err error
	state.BookmarkID, err = e.upsertNote(ctx, state.BookmarkID, bundle)
	if err != nil {
		return state, fmt.Errorf("save dossier: %w", err)
	}
	if oldBookmark != state.BookmarkID {
		state.Tags = ""
	}

	tags := bundle.exportTags()
	tagKey := strings.Join(tags, ",")
	if state.Tags != tagKey {
		if _, err := e.tagBookmark(ctx, state.BookmarkID, tags); err != nil {
			return state, fmt.Errorf("tag dossier: %w", err)
		}
		state.Tags = tagKey
	}
	if e.mode == "list" {
		if err := e.syncList(ctx, bundle, &state, tags, tagKey); err != nil {
			return state, err
		}
	}
	state.ContentHash = bundle.ContentHash
	state.Mode = e.mode
	return state, nil
}

func (e KarakeepExporter) upsertNote(ctx context.Context, id string, bundle StoryBundle) (string, error) {
	payload := map[string]string{
		"title":   truncateExcerpt(bundle.Title, 240),
		"text":    fitKarakeepText(bundle.Markdown, 100_000, "\n\n_Dossier shortened to fit Karakeep._\n"),
		"summary": bundle.Summary,
	}
	if id != "" {
		status, err := e.request(ctx, http.MethodPatch, bookmarkPath(id), payload, nil)
		if status != http.StatusNotFound {
			return id, err
		}
	}
	payload["type"] = "text"
	return e.create(ctx, "/api/v1/bookmarks", payload)
}

func (e KarakeepExporter) syncList(ctx context.Context, bundle StoryBundle, state *ExporterState, tags []string, tagKey string) error {
	if state.ListID == "" {
		listID, err := e.create(ctx, "/api/v1/lists", map[string]string{
			"name": fitKarakeepText(strings.TrimSpace(bundle.Title), 100, "…"),
			"icon": "📰",
		})
		if err != nil {
			return fmt.Errorf("create list: %w", err)
		}
		state.ListID = listID
	}
	listPath := "/api/v1/lists/" + url.PathEscape(state.ListID)
	if status, err := e.attachBookmark(ctx, listPath, state.BookmarkID); err != nil {
		if status == http.StatusNotFound {
			// The dossier was just upserted, so the missing object is the list.
			state.ListID = ""
			for link, saved := range state.LinkStates {
				saved.Attached = false
				state.LinkStates[link] = saved
			}
		}
		return fmt.Errorf("attach dossier to list: %w", err)
	}

	if state.LinkStates == nil {
		state.LinkStates = make(map[string]bookmarkLink)
	}
	for _, links := range [][]StoryLink{bundle.Sources, bundle.SocialVoices} {
		for _, link := range links {
			if err := e.syncLink(ctx, listPath, link, state.LinkStates, tags, tagKey); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e KarakeepExporter) syncLink(ctx context.Context, listPath string, link StoryLink, saved map[string]bookmarkLink, tags []string, tagKey string) error {
	href, err := url.Parse(link.URL)
	if err != nil || href.Hostname() == "" || (href.Scheme != "http" && href.Scheme != "https") {
		return nil
	}
	href.Fragment = ""
	normalizedURL := href.String()
	record, exists := saved[normalizedURL]
	if !exists && len(saved) >= karakeepLinkLimit {
		return nil
	}
	if record.ID == "" {
		record = bookmarkLink{}
		record.ID, err = e.create(ctx, "/api/v1/bookmarks", map[string]string{
			"type":  "link",
			"url":   normalizedURL,
			"title": truncateExcerpt(link.Title, 240),
		})
		if err != nil {
			return fmt.Errorf("create link bookmark: %w", err)
		}
		saved[normalizedURL] = record
	}
	if !record.Attached {
		if status, err := e.attachBookmark(ctx, listPath, record.ID); err != nil {
			if status == http.StatusNotFound {
				delete(saved, normalizedURL)
			}
			return fmt.Errorf("attach link to list: %w", err)
		}
		record.Attached = true
		saved[normalizedURL] = record
	}
	if record.Tags != tagKey {
		if status, err := e.tagBookmark(ctx, record.ID, tags); err != nil {
			if status == http.StatusNotFound {
				delete(saved, normalizedURL)
			}
			return fmt.Errorf("tag link bookmark: %w", err)
		}
		record.Tags = tagKey
		saved[normalizedURL] = record
	}
	return nil
}

// Karakeep measures text and list name limits in UTF-16 code units.
func fitKarakeepText(value string, limit int, suffix string) string {
	units, cut := 0, len(value)
	for offset, r := range value {
		if units <= limit-len(suffix) {
			cut = offset
		}
		units++
		if r > '\uFFFF' {
			units++
		}
		if units > limit {
			return value[:cut] + suffix
		}
	}
	return value
}

func bookmarkPath(id string) string {
	return "/api/v1/bookmarks/" + url.PathEscape(id)
}

func (e KarakeepExporter) tagBookmark(ctx context.Context, id string, names []string) (int, error) {
	tags := make([]map[string]string, 0, len(names))
	for _, name := range names {
		tags = append(tags, map[string]string{"tagName": name})
	}
	return e.request(ctx, http.MethodPost, bookmarkPath(id)+"/tags", map[string]any{"tags": tags}, nil)
}

func (e KarakeepExporter) attachBookmark(ctx context.Context, listPath, id string) (int, error) {
	return e.request(ctx, http.MethodPut, listPath+"/bookmarks/"+url.PathEscape(id), nil, nil)
}

func (e KarakeepExporter) create(ctx context.Context, path string, payload any) (string, error) {
	var created struct {
		ID string `json:"id"`
	}
	if _, err := e.request(ctx, http.MethodPost, path, payload, &created); err != nil {
		return "", err
	}
	if created.ID == "" {
		return "", errors.New("Karakeep returned an empty ID")
	}
	return created.ID, nil
}

func (e KarakeepExporter) request(ctx context.Context, method, path string, payload any, out any) (int, error) {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return 0, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, e.endpoint+path, body)
	if err != nil {
		return 0, errors.New("invalid Karakeep endpoint")
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+e.apiKey)
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, exportRequestCause(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if out != nil {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out); err != nil {
			return resp.StatusCode, errors.New("invalid Karakeep response")
		}
	} else {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	}
	return resp.StatusCode, nil
}
