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
	"sync"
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

// IntakedSender sends one story copy to intaked when the reader asks for it. If
// the reader turns it on, it also keeps tracked stories there (intaked_auto.go).
type IntakedSender struct {
	db         *db.DB
	copies     *StoryCopyService
	endpoint   string
	token      string
	client     *http.Client
	retryDelay time.Duration
	locks      sync.Map // One *sync.RWMutex per story.
}

func NewIntakedSender(d *db.DB, copies *StoryCopyService, endpoint, token string) *IntakedSender {
	return &IntakedSender{
		db: d, copies: copies, endpoint: endpoint, token: token, retryDelay: time.Second,
		// The key must not follow a redirect to another address.
		client: &http.Client{Timeout: 20 * time.Second, CheckRedirect: refuseExportRedirect},
	}
}

// StoryCopySend describes this copy and the story's document in intaked.
// OlderInIntaked is true when an older copy of the same story is currently in
// intaked, so sending this copy replaces it. NewerInIntaked is true when a
// newer copy is already in intaked, so this older copy will not overwrite it.
type StoryCopySend struct {
	URL              string    `json:"url,omitempty"`
	Error            string    `json:"error,omitempty"`
	PartlySearchable bool      `json:"partly_searchable,omitempty"`
	OlderInIntaked   bool      `json:"older_in_intaked,omitempty"`
	NewerInIntaked   bool      `json:"newer_in_intaked,omitempty"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// StoryCopyRemove is the result of removing a story's document from intaked.
// Error is empty once it is gone (Sent is then nil). When removal fails, Sent
// keeps the existing intaked state so the reader keeps the link.
type StoryCopyRemove struct {
	Sent  *StoryCopySend `json:"sent"`
	Error string         `json:"error,omitempty"`
}

// Status returns the intaked state for this copy, or nil when neither this
// copy nor another copy of the same story has been sent or tried.
func (s *IntakedSender) Status(ctx context.Context, copyID int64) (*StoryCopySend, error) {
	var docID, docUpdated, attemptErr, attemptUpdated string
	var docCopyID int64
	var docPartly bool
	err := s.db.QueryRow(ctx, `SELECT
			COALESCE(d.document_id, ''),
			COALESCE(d.copy_id, 0),
			COALESCE(d.partly_searchable, 0),
			COALESCE(d.updated_at, ''),
			COALESCE(s.error, ''),
			COALESCE(s.updated_at, '')
		FROM story_copies c
		LEFT JOIN story_intaked_documents d ON d.kind = c.kind AND d.target_id = c.target_id
		LEFT JOIN story_copy_sends s ON s.copy_id = c.id
		WHERE c.id = ?`, copyID).
		Scan(&docID, &docCopyID, &docPartly, &docUpdated, &attemptErr, &attemptUpdated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load send of story copy %d: %w", copyID, err)
	}
	hasDoc := docID != ""
	hasErr := attemptErr != "" && (!hasDoc || (docCopyID <= copyID && attemptUpdated >= docUpdated))
	if !hasDoc && !hasErr {
		return nil, nil
	}
	out := StoryCopySend{}
	updatedRaw := docUpdated
	if hasDoc {
		out.URL = s.endpoint + "/flow/doc/" + url.PathEscape(docID)
		out.OlderInIntaked = docCopyID < copyID
		out.NewerInIntaked = docCopyID > copyID
		out.PartlySearchable = docCopyID == copyID && docPartly
	}
	if hasErr {
		out.Error = attemptErr
		updatedRaw = attemptUpdated
	}
	if updatedRaw != "" {
		parsed, err := db.ParseTime(updatedRaw)
		if err != nil {
			return nil, fmt.Errorf("parse send time of story copy %d: %w", copyID, err)
		}
		out.UpdatedAt = parsed
	}
	return &out, nil
}

// Send delivers a copy and records the result. Sending a newer copy of a story
// that already arrived replaces its document in intaked, keeping the original
// source_id so pre-existing documents update in place. Sending an older copy
// when a newer copy is already in intaked returns the current status without
// overwriting the newer document. A failed delivery is a result, not an error.
func (s *IntakedSender) Send(ctx context.Context, copyID int64) (*StoryCopySend, error) {
	saved, err := s.copies.Get(ctx, copyID)
	if err != nil {
		return nil, err
	}
	lock := s.storyLock(saved.Kind, saved.TargetID)
	lock.RLock()
	defer lock.RUnlock()
	var sourceID, evidenceHash, priorDocUpdated, priorAttemptUpdated string
	var docCopyID int64
	err = s.db.QueryRow(ctx, `SELECT
			c.evidence_hash,
			COALESCE(d.source_id, ''),
			COALESCE(d.copy_id, 0),
			COALESCE(d.updated_at, ''),
			COALESCE(s.updated_at, '')
		FROM story_copies c
		LEFT JOIN story_intaked_documents d ON d.kind = c.kind AND d.target_id = c.target_id
		LEFT JOIN story_copy_sends s ON s.copy_id = c.id
		WHERE c.id = ?`, copyID).
		Scan(&evidenceHash, &sourceID, &docCopyID, &priorDocUpdated, &priorAttemptUpdated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load intaked state for story copy %d: %w", copyID, err)
	}
	if docCopyID > copyID {
		return s.Status(ctx, copyID)
	}
	if sourceID == "" {
		sourceID = newIntakedSourceID(saved.Kind, saved.TargetID)
	}

	// Finish and record the result even if the reader closes the page.
	deliverCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), intakedTimeout)
	defer cancel()
	envelope := newIntakedEnvelope(saved, sourceID)
	documentID, problem := s.deliver(deliverCtx, envelope)

	recordCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	if err := s.record(recordCtx, saved, sourceID, documentID, problem, evidenceHash, envelope.partlySearchable(), priorDocUpdated, priorAttemptUpdated); err != nil {
		return nil, fmt.Errorf("record send of story copy %d: %w", copyID, err)
	}
	result, err := s.Status(recordCtx, copyID)
	if err == nil && result == nil {
		return nil, ErrNotFound // Deleted while it was on its way.
	}
	return result, err
}

func (s *IntakedSender) record(ctx context.Context, saved *StoryCopy, sourceID, documentID, problem, evidenceHash string, partlySearchable bool, priorDocUpdated, priorAttemptUpdated string) error {
	now := db.Now()
	if problem != "" {
		_, err := s.db.Exec(ctx, `INSERT INTO story_copy_sends (copy_id, document_id, error, partly_searchable, updated_at)
			SELECT c.id, '', ?, ?, ?
			FROM story_copies c
			LEFT JOIN story_intaked_documents d ON d.kind = c.kind AND d.target_id = c.target_id
			WHERE c.id = ? AND COALESCE(d.updated_at, '') = ?
			ON CONFLICT (copy_id) DO UPDATE SET
				error = excluded.error,
				updated_at = excluded.updated_at
			WHERE story_copy_sends.error <> '' OR story_copy_sends.updated_at = ?`,
			problem, partlySearchable, now, saved.ID, priorDocUpdated, priorAttemptUpdated)
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(ctx, `INSERT INTO story_intaked_documents
		(kind, target_id, source_id, document_id, copy_id, evidence_hash, partly_searchable, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (kind, target_id) DO UPDATE SET
			document_id = excluded.document_id,
			copy_id = excluded.copy_id,
			evidence_hash = excluded.evidence_hash,
			partly_searchable = excluded.partly_searchable,
			updated_at = excluded.updated_at
		WHERE excluded.copy_id >= story_intaked_documents.copy_id`,
		saved.Kind, saved.TargetID, sourceID, documentID, saved.ID, evidenceHash, partlySearchable, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO story_copy_sends (copy_id, document_id, error, partly_searchable, updated_at)
		SELECT id, ?, '', ?, ? FROM story_copies WHERE id = ?
		ON CONFLICT (copy_id) DO UPDATE SET
			document_id = excluded.document_id,
			error = '',
			partly_searchable = excluded.partly_searchable,
			updated_at = excluded.updated_at`,
		documentID, partlySearchable, now, saved.ID); err != nil {
		return err
	}
	return tx.Commit()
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

// newIntakedSourceID names a story's document in intaked, whichever copy it holds.
func newIntakedSourceID(kind string, id int64) string { return fmt.Sprintf("copy:%s:%d", kind, id) }

// partlySearchable reports whether intaked's keyword search can miss the end.
func (e intakedEnvelope) partlySearchable() bool {
	return utf8.RuneCountInString(e.Title)+1+utf8.RuneCountInString(e.ContentText) > intakedSearchChars
}

// newIntakedEnvelope builds the document under sourceID, so a newer copy of the
// same story updates the existing document instead of creating a second one.
// The summary and reactions come first, because keyword search can miss the end
// of a very long story.
func newIntakedEnvelope(c *StoryCopy, sourceID string) intakedEnvelope {
	story := fmt.Sprintf("%s:%d", c.Kind, c.TargetID)
	out := intakedEnvelope{
		Source: "edition", SourceID: sourceID, Title: intakedText(c.Title),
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

// Remove deletes the story's document from intaked and clears Edition's local
// link once intaked confirms removal (or reports it already gone). If a newer
// copy is already in intaked, an older copy refuses to remove it. A failed
// removal is a result with Error set and keeps the link. Either way the story is
// never sent automatically again, because the reader wanted it gone.
func (s *IntakedSender) Remove(ctx context.Context, copyID int64) (*StoryCopyRemove, error) {
	var kind string
	var targetID int64
	err := s.db.QueryRow(ctx, `SELECT kind, target_id FROM story_copies WHERE id = ?`, copyID).Scan(&kind, &targetID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load story copy %d: %w", copyID, err)
	}
	lock := s.storyLock(kind, targetID)
	lock.Lock()
	defer lock.Unlock()
	var sourceID, priorDocUpdated string
	var docCopyID int64
	err = s.db.QueryRow(ctx, `SELECT
			COALESCE(d.source_id, ''),
			COALESCE(d.copy_id, 0),
			COALESCE(d.updated_at, '')
		FROM story_copies c
		LEFT JOIN story_intaked_documents d ON d.kind = c.kind AND d.target_id = c.target_id
		WHERE c.id = ?`, copyID).
		Scan(&sourceID, &docCopyID, &priorDocUpdated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load intaked state for story copy %d: %w", copyID, err)
	}
	if sourceID == "" {
		return &StoryCopyRemove{Sent: nil}, nil
	}
	if docCopyID > copyID {
		status, err := s.Status(ctx, copyID)
		return &StoryCopyRemove{Sent: status}, err
	}
	if err := s.stopAutoSend(ctx, kind, targetID); err != nil {
		return nil, fmt.Errorf("stop automatic sends of %s:%d: %w", kind, targetID, err)
	}

	// Finish and clear local state even if the reader closes the page.
	removeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), intakedTimeout)
	defer cancel()
	problem := s.removeRemote(removeCtx, sourceID)

	recordCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	if problem != "" {
		var exists int
		if err := s.db.QueryRow(recordCtx, `SELECT 1 FROM story_copies WHERE id = ?`, copyID).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		} else if err != nil {
			return nil, fmt.Errorf("check story copy %d after failed remove: %w", copyID, err)
		}
		status, err := s.Status(recordCtx, copyID)
		if err != nil {
			return nil, err
		}
		return &StoryCopyRemove{Sent: status, Error: problem}, nil
	}

	if err := s.clearDocument(recordCtx, kind, targetID, sourceID, priorDocUpdated); err != nil {
		return nil, fmt.Errorf("clear intaked record for story copy %d: %w", copyID, err)
	}
	var exists int
	if err := s.db.QueryRow(recordCtx, `SELECT 1 FROM story_copies WHERE id = ?`, copyID).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, fmt.Errorf("check story copy %d after remove: %w", copyID, err)
	}
	status, err := s.Status(recordCtx, copyID)
	if err != nil {
		return nil, err
	}
	return &StoryCopyRemove{Sent: status}, nil
}

func (s *IntakedSender) clearDocument(ctx context.Context, kind string, targetID int64, sourceID, priorDocUpdated string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(ctx, `DELETE FROM story_intaked_documents
		WHERE kind = ? AND target_id = ? AND source_id = ? AND updated_at = ?`,
		kind, targetID, sourceID, priorDocUpdated)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n > 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM story_copy_sends
			WHERE copy_id IN (SELECT id FROM story_copies WHERE kind = ? AND target_id = ?)`,
			kind, targetID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *IntakedSender) removeRemote(ctx context.Context, sourceID string) string {
	for attempt := 1; ; attempt++ {
		problem, retry := s.deleteDocument(ctx, sourceID)
		if !retry || attempt == intakedAttempts {
			return problem
		}
		select {
		case <-ctx.Done():
			return problem
		case <-time.After(time.Duration(attempt) * s.retryDelay):
		}
	}
}

func (s *IntakedSender) deleteDocument(ctx context.Context, sourceID string) (problem string, retry bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, s.endpoint+"/documents/edition/"+url.PathEscape(sourceID), nil)
	if err != nil {
		return "Edition’s intaked address isn’t valid.", false
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	resp, err := s.client.Do(req)
	if err != nil {
		return "Intaked didn’t answer.", true
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		// An older intaked without the DELETE route returns an empty 404.
		// Only treat 404 as already removed when intaked returns its JSON
		// AppError::NotFound envelope.
		var notFound struct {
			Success *bool  `json:"success"`
			Error   string `json:"error"`
		}
		if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&notFound) == nil &&
			notFound.Success != nil && !*notFound.Success && strings.TrimSpace(notFound.Error) != "" {
			return "", false
		}
		return "Intaked doesn’t support removing documents yet.", false
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return "Intaked refused Edition’s key.", false
	case resp.StatusCode == http.StatusMethodNotAllowed:
		return "Intaked doesn’t support removing documents yet.", false
	case resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests:
		return fmt.Sprintf("Intaked had a problem (HTTP %d).", resp.StatusCode), true
	case resp.StatusCode != http.StatusOK:
		return fmt.Sprintf("Intaked didn’t remove this copy (HTTP %d).", resp.StatusCode), false
	}
	var receipt struct {
		Success bool `json:"success"`
		Data    struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&receipt)
	if err == nil && receipt.Success && receipt.Data.Status == "deleted" {
		return "", false
	}
	return "Intaked’s answer didn’t confirm removal.", true
}
