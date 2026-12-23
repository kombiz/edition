package service

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/obra/edition/internal/db"
)

const (
	// Intaked refuses a larger request.
	intakedMaxBytes = 2 << 20
	// Intaked's keyword search reads the title and text up to this many characters.
	intakedSearchChars = 250_000
	intakedAttempts    = 3
	// The reader waits for the answer, so all attempts share one limit.
	intakedTimeout = 45 * time.Second
)

// IntakedSender sends one story copy to intaked when the reader asks for it.
type IntakedSender struct {
	db         *db.DB
	copies     *StoryCopyService
	endpoint   string
	token      string
	client     *http.Client
	retryDelay time.Duration
}

func NewIntakedSender(d *db.DB, copies *StoryCopyService, endpoint, token string) *IntakedSender {
	return &IntakedSender{
		db: d, copies: copies, endpoint: endpoint, token: token, retryDelay: time.Second,
		// The key must not follow a redirect to another address.
		client: &http.Client{Timeout: 20 * time.Second, CheckRedirect: refuseExportRedirect},
	}
}

// StoryCopySend is the result of the last try. Error is empty once it arrived.
type StoryCopySend struct {
	URL              string    `json:"url,omitempty"`
	Error            string    `json:"error,omitempty"`
	PartlySearchable bool      `json:"partly_searchable,omitempty"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// Status returns the last result, or nil for a copy that was never sent.
func (s *IntakedSender) Status(ctx context.Context, copyID int64) (*StoryCopySend, error) {
	var out StoryCopySend
	var documentID string
	err := s.db.QueryRow(ctx, `SELECT document_id, error, partly_searchable, updated_at
		FROM story_copy_sends WHERE copy_id = ?`, copyID).
		Scan(&documentID, &out.Error, &out.PartlySearchable, db.ScanTime(&out.UpdatedAt))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load send of story copy %d: %w", copyID, err)
	}
	if documentID != "" {
		out.URL = s.endpoint + "/flow/doc/" + url.PathEscape(documentID)
	}
	return &out, nil
}

// Send delivers a copy and records the result. A copy that already arrived is
// not sent again. A failed delivery is a result, not an error.
func (s *IntakedSender) Send(ctx context.Context, copyID int64) (*StoryCopySend, error) {
	if last, err := s.Status(ctx, copyID); err != nil || (last != nil && last.Error == "") {
		return last, err
	}
	hash := ""
	err := s.db.QueryRow(ctx, `SELECT evidence_hash FROM story_copies WHERE id = ?`, copyID).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load hash of story copy %d: %w", copyID, err)
	}
	saved, err := s.copies.Get(ctx, copyID)
	if err != nil {
		return nil, err
	}

	// Finish and record the result even if the reader closes the page.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), intakedTimeout)
	defer cancel()
	envelope := newIntakedEnvelope(saved, hash)
	documentID, problem := s.deliver(ctx, envelope)

	recordCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	searchable := utf8.RuneCountInString(envelope.Title)+1+utf8.RuneCountInString(envelope.ContentText) <= intakedSearchChars
	if _, err := s.db.Exec(recordCtx, `INSERT INTO story_copy_sends (copy_id, document_id, error, partly_searchable, updated_at)
		SELECT id, ?, ?, ?, ? FROM story_copies WHERE id = ?
		ON CONFLICT (copy_id) DO UPDATE SET document_id = excluded.document_id, error = excluded.error,
			partly_searchable = excluded.partly_searchable, updated_at = excluded.updated_at
		WHERE story_copy_sends.error <> ''`,
		documentID, problem, !searchable, db.Now(), copyID); err != nil {
		return nil, fmt.Errorf("record send of story copy %d: %w", copyID, err)
	}
	result, err := s.Status(recordCtx, copyID)
	if err == nil && result == nil {
		return nil, ErrNotFound // Deleted while it was on its way.
	}
	return result, err
}

// intakedEnvelope is the document intaked stores. It names every field that
// leaves Edition. Tags stay out: a copy keeps the reader's own among the AI's.
type intakedEnvelope struct {
	Source      string      `json:"source"`
	SourceID    string      `json:"source_id"`
	Title       string      `json:"title"`
	ContentText string      `json:"content_text"`
	ContentType string      `json:"content_type"`
	Meta        intakedMeta `json:"meta"`
}

type intakedMeta struct {
	Story     string          `json:"edition_story"`
	CopiedAt  time.Time       `json:"copied_at"`
	Sources   []intakedSource `json:"story_sources"`
	Reactions int             `json:"reaction_count"`
}

type intakedSource struct {
	Title       string     `json:"title"`
	URL         string     `json:"url"`
	Publisher   string     `json:"publisher"`
	Author      string     `json:"author,omitempty"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
	Kept        string     `json:"kept"`
}

// newIntakedEnvelope names the document after what the copy quotes, so sending
// the same copy twice updates one document. The summary and reactions come
// first, because keyword search can miss the end of a very long story.
func newIntakedEnvelope(c *StoryCopy, evidenceHash string) intakedEnvelope {
	story := fmt.Sprintf("%s:%d", c.Kind, c.TargetID)
	out := intakedEnvelope{
		Source: "edition", SourceID: "copy:" + story + ":" + evidenceHash[:16], Title: intakedText(c.Title),
		ContentType: "text/plain",
		Meta:        intakedMeta{Story: story, CopiedAt: c.CreatedAt, Sources: []intakedSource{}, Reactions: len(c.Reactions)},
	}
	var b strings.Builder
	section := func(lines ...string) {
		for _, line := range lines {
			if line = strings.TrimSpace(line); line != "" {
				b.WriteString(line + "\n")
			}
		}
		b.WriteString("\n")
	}
	if c.Summary != "" {
		section("Edition's summary", c.Summary)
	}
	for _, r := range c.Reactions {
		quoted := ""
		if r.QuotedText != "" {
			quoted = "Quoting @" + strings.TrimPrefix(r.QuotedAuthor, "@") + ": " + r.QuotedText
		}
		section("Reaction by "+r.Author+" on "+r.Publisher, r.URL, r.Body, quoted, r.QuotedURL)
	}
	for _, source := range c.Sources {
		section(source.Title, strings.Trim(source.Publisher+" · "+source.Author, " ·"), source.URL, source.Body)
		out.Meta.Sources = append(out.Meta.Sources, intakedSource{
			Title: intakedText(source.Title), URL: intakedText(source.URL), Publisher: intakedText(source.Publisher),
			Author: intakedText(source.Author), PublishedAt: source.PublishedAt, Kept: source.Kept,
		})
	}
	out.ContentText = intakedText(strings.TrimSpace(b.String()))
	return out
}

// intakedText drops NUL, which intaked's database cannot store.
func intakedText(s string) string { return strings.ReplaceAll(s, "\x00", "") }

// deliver returns intaked's document ID, or a problem to show the reader.
func (s *IntakedSender) deliver(ctx context.Context, envelope intakedEnvelope) (documentID, problem string) {
	body, err := json.Marshal(envelope)
	if err != nil {
		return "", "Edition couldn’t prepare this copy."
	}
	if len(body) > intakedMaxBytes {
		return "", "This copy is larger than intaked accepts (2 MB)."
	}
	for attempt := 1; ; attempt++ {
		var retry bool
		documentID, problem, retry = s.post(ctx, body)
		if !retry || attempt == intakedAttempts {
			return documentID, problem
		}
		select {
		case <-ctx.Done():
			return "", problem
		case <-time.After(time.Duration(attempt) * s.retryDelay):
		}
	}
}

func (s *IntakedSender) post(ctx context.Context, body []byte) (documentID, problem string, retry bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint+"/ingest", bytes.NewReader(body))
	if err != nil {
		return "", "Edition’s intaked address isn’t valid.", false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.token)
	resp, err := s.client.Do(req)
	if err != nil {
		return "", "Intaked didn’t answer.", true
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return "", "Intaked refused Edition’s key.", false
	case resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests:
		return "", fmt.Sprintf("Intaked had a problem (HTTP %d).", resp.StatusCode), true
	case resp.StatusCode != http.StatusOK:
		return "", fmt.Sprintf("Intaked didn’t accept this copy (HTTP %d).", resp.StatusCode), false
	}
	// Success needs a receipt that names the stored document. After a merge,
	// this is the document that intaked kept.
	var receipt struct {
		Success bool `json:"success"`
		Data    struct {
			DocumentID string `json:"document_id"`
			Status     string `json:"status"`
		} `json:"data"`
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&receipt)
	if err == nil && receipt.Success && receipt.Data.DocumentID != "" {
		switch receipt.Data.Status {
		case "created", "updated", "duplicate", "merged":
			return receipt.Data.DocumentID, "", false
		}
	}
	return "", "Intaked’s answer didn’t confirm the copy.", true
}
