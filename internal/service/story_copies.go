package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/obra/edition/internal/config"
	"github.com/obra/edition/internal/db"
)

const (
	storyCopySourceMaxRunes = 100_000
	storyCopyMatchLimit     = 1000
)

// StoryCopyService keeps dated copies of stories. A copy owns its text, so it
// stays readable and searchable after the story changes or is cleaned up.
type StoryCopyService struct {
	db       *db.DB
	features config.Features
}

func NewStoryCopyService(d *db.DB, features config.Features) *StoryCopyService {
	return &StoryCopyService{db: d, features: features}
}

// StoryCopySummary describes one copy in a list. Match is set on search results.
type StoryCopySummary struct {
	ID               int64           `json:"id"`
	Kind             string          `json:"kind"`
	TargetID         int64           `json:"target_id"`
	Version          int             `json:"version"`
	Title            string          `json:"title"`
	Tags             []string        `json:"tags"`
	SourceCount      int             `json:"source_count"`
	ReactionCount    int             `json:"reaction_count"`
	OmittedReactions int             `json:"omitted_reactions"`
	Live             bool            `json:"live"`
	CreatedAt        time.Time       `json:"created_at"`
	Match            *StoryCopyMatch `json:"match,omitempty"`
}

// StoryCopyMatch names the passage that matched a search.
type StoryCopyMatch struct {
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Author  string `json:"author"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
}

// StoryCopy is one full copy. Summary is Edition's own text. Sources and
// Reactions quote other people.
type StoryCopy struct {
	StoryCopySummary
	Summary   string          `json:"summary"`
	Sources   []StoryCopyPart `json:"sources"`
	Reactions []StoryCopyPart `json:"reactions"`
}

// StoryCopyPart is one quoted source or reaction. Kept says which text a source
// had when copied: article, feed or link.
type StoryCopyPart struct {
	Title        string     `json:"title,omitempty"`
	URL          string     `json:"url"`
	Publisher    string     `json:"publisher"`
	Author       string     `json:"author,omitempty"`
	PublishedAt  *time.Time `json:"published_at,omitempty"`
	Body         string     `json:"body"`
	Kept         string     `json:"kept,omitempty"`
	Shortened    bool       `json:"shortened,omitempty"`
	QuotedAuthor string     `json:"quoted_author,omitempty"`
	QuotedText   string     `json:"quoted_text,omitempty"`
	QuotedURL    string     `json:"quoted_url,omitempty"`
}

// Save copies the story as it is now. When its sources and reactions match the
// newest copy, it returns that copy and reports false.
func (s *StoryCopyService) Save(ctx context.Context, kind string, id int64) (*StoryCopy, bool, error) {
	if (kind != "cluster" && kind != "article") || id <= 0 {
		return nil, false, ErrInvalidInput
	}
	draft, err := s.collect(ctx, kind, id)
	if err != nil {
		return nil, false, err
	}
	hash, err := storyCopyEvidenceHash(draft)
	if err != nil {
		return nil, false, err
	}
	copyID, created, err := s.store(ctx, draft, hash)
	if err != nil {
		return nil, false, fmt.Errorf("save copy of %s:%d: %w", kind, id, err)
	}
	saved, err := s.Get(ctx, copyID)
	return saved, created, err
}

func (s *StoryCopyService) collect(ctx context.Context, kind string, id int64) (*StoryCopy, error) {
	draft := &StoryCopy{StoryCopySummary: StoryCopySummary{Kind: kind, TargetID: id}}
	members := `a.id = ?`
	if kind == "cluster" {
		members = `a.id IN (SELECT article_id FROM story_cluster_articles WHERE cluster_id = ?)`
		err := s.db.QueryRow(ctx, `SELECT headline, COALESCE(overview_md, '') FROM story_clusters WHERE id = ?`, id).
			Scan(&draft.Title, &draft.Summary)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("load story %d: %w", id, err)
		}
	}

	rows, err := s.db.Query(ctx, `SELECT a.title, a.url, `+feedTitleColumn+`, COALESCE(a.author, ''), a.published_at,
		COALESCE(a.extracted_text, ''), COALESCE(a.content_text, '')
		FROM articles a JOIN feeds f ON f.id = a.feed_id
		WHERE `+members+` ORDER BY a.published_at DESC, a.id DESC`, id)
	if err != nil {
		return nil, fmt.Errorf("load sources of %s:%d: %w", kind, id, err)
	}
	defer rows.Close()
	for rows.Next() {
		var part StoryCopyPart
		var pageText, feedText string
		if err := rows.Scan(&part.Title, &part.URL, &part.Publisher, &part.Author, db.ScanNullTime(&part.PublishedAt),
			&pageText, &feedText); err != nil {
			return nil, err
		}
		part.Kept, part.Body = "link", ""
		if text := strings.TrimSpace(pageText); text != "" {
			part.Kept, part.Body = "article", text
		} else if text := strings.TrimSpace(feedText); text != "" {
			part.Kept, part.Body = "feed", text
		}
		if runes := []rune(part.Body); len(runes) > storyCopySourceMaxRunes {
			part.Body, part.Shortened = string(runes[:storyCopySourceMaxRunes]), true
		}
		draft.Sources = append(draft.Sources, part)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(draft.Sources) == 0 {
		return nil, ErrNotFound
	}
	if kind == "article" {
		draft.Title = draft.Sources[0].Title
	}

	headline, tags, err := loadStoryEnrichment(ctx, s.db, s.features, kind, id)
	if err != nil {
		return nil, err
	}
	if headline != "" {
		draft.Title = headline
	}
	draft.Tags = tags
	return draft, s.collectReactions(ctx, draft)
}

func (s *StoryCopyService) collectReactions(ctx context.Context, draft *StoryCopy) error {
	voices, err := (&ArchiveService{db: s.db}).loadAllVoices(ctx, draft.Kind, draft.TargetID)
	if err != nil {
		return err
	}
	for _, voice := range voices {
		posted := voice.postedAt
		draft.Reactions = append(draft.Reactions, StoryCopyPart{
			Title: voice.displayName, URL: voice.postURL, Publisher: voice.platform,
			Author: "@" + strings.TrimPrefix(voice.handle, "@"), PublishedAt: &posted, Body: voice.text,
			QuotedAuthor: voice.quotedAuthor, QuotedText: voice.quotedText, QuotedURL: voice.quotedURL,
		})
	}
	attached := `spa.article_id = ?1`
	if draft.Kind == "cluster" {
		attached = `spa.cluster_id = ?1 OR spa.article_id IN (SELECT article_id FROM story_cluster_articles WHERE cluster_id = ?1)`
	}
	var total int
	if err := s.db.QueryRow(ctx, `SELECT count(DISTINCT sp.id) FROM social_post_attachments spa
		JOIN social_posts sp ON sp.id = spa.social_post_id
		JOIN social_accounts sa ON sa.id = sp.author_id
		WHERE sa.muted = 0 AND (`+attached+`)`, draft.TargetID).Scan(&total); err != nil {
		return fmt.Errorf("count reactions: %w", err)
	}
	draft.OmittedReactions = max(0, total-len(draft.Reactions))
	return nil
}

// storyCopyEvidenceHash covers the quoted material only. Like counts, the order
// they produce, and a rewritten overview do not make a new version.
func storyCopyEvidenceHash(draft *StoryCopy) (string, error) {
	lines := make([]string, 0, len(draft.Sources)+len(draft.Reactions))
	for i, parts := range [][]StoryCopyPart{draft.Sources, draft.Reactions} {
		for _, part := range parts {
			line, err := json.Marshal([]any{i, part.URL, part.Title, part.Author, part.Body, part.Kept, part.QuotedText})
			if err != nil {
				return "", err
			}
			lines = append(lines, string(line))
		}
	}
	slices.Sort(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:]), nil
}

func (s *StoryCopyService) store(ctx context.Context, draft *StoryCopy, hash string) (int64, bool, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = tx.Rollback() }()

	var lastID int64
	var lastVersion int
	var lastHash string
	err = tx.QueryRow(ctx, `SELECT id, version, evidence_hash FROM story_copies
		WHERE kind = ? AND target_id = ? ORDER BY version DESC LIMIT 1`, draft.Kind, draft.TargetID).
		Scan(&lastID, &lastVersion, &lastHash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, false, err
	}
	if err == nil && lastHash == hash {
		return lastID, false, nil
	}

	var copyID int64
	if err := tx.QueryRow(ctx, `INSERT INTO story_copies
		(kind, target_id, version, title, tags, evidence_hash, omitted_reactions, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		draft.Kind, draft.TargetID, lastVersion+1, draft.Title, db.JSONStrings(draft.Tags), hash, draft.OmittedReactions, db.Now()).
		Scan(&copyID); err != nil {
		return 0, false, err
	}
	insert := func(kind string, part StoryCopyPart) error {
		var published any
		if part.PublishedAt != nil {
			published = db.FormatTime(*part.PublishedAt)
		}
		_, err := tx.Exec(ctx, `INSERT INTO story_copy_parts
			(copy_id, kind, title, url, publisher, author, published_at, body, kept, shortened, quoted_author, quoted_text, quoted_url)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			copyID, kind, part.Title, part.URL, part.Publisher, part.Author, published, part.Body, part.Kept, part.Shortened,
			part.QuotedAuthor, part.QuotedText, part.QuotedURL)
		return err
	}
	if err := insert("summary", StoryCopyPart{Title: draft.Title, Body: draft.Summary}); err != nil {
		return 0, false, err
	}
	for _, part := range draft.Sources {
		if err := insert("source", part); err != nil {
			return 0, false, err
		}
	}
	for _, part := range draft.Reactions {
		if err := insert("reaction", part); err != nil {
			return 0, false, err
		}
	}
	return copyID, true, tx.Commit()
}

const storyCopySummarySQL = `SELECT c.id, c.kind, c.target_id, c.version, c.title, c.tags, c.omitted_reactions, c.created_at,
	(SELECT count(*) FROM story_copy_parts p WHERE p.copy_id = c.id AND p.kind = 'source'),
	(SELECT count(*) FROM story_copy_parts p WHERE p.copy_id = c.id AND p.kind = 'reaction'),
	CASE c.kind WHEN 'cluster' THEN EXISTS (SELECT 1 FROM story_clusters WHERE id = c.target_id)
		ELSE EXISTS (SELECT 1 FROM articles WHERE id = c.target_id) END
	FROM story_copies c`

func scanStoryCopySummary(row interface{ Scan(...any) error }) (StoryCopySummary, error) {
	var c StoryCopySummary
	err := row.Scan(&c.ID, &c.Kind, &c.TargetID, &c.Version, &c.Title, db.ScanStringSlice(&c.Tags), &c.OmittedReactions,
		db.ScanTime(&c.CreatedAt), &c.SourceCount, &c.ReactionCount, &c.Live)
	return c, err
}

// Get returns one full copy.
func (s *StoryCopyService) Get(ctx context.Context, id int64) (*StoryCopy, error) {
	summary, err := scanStoryCopySummary(s.db.QueryRow(ctx, storyCopySummarySQL+` WHERE c.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load story copy %d: %w", id, err)
	}
	out := &StoryCopy{StoryCopySummary: summary, Sources: []StoryCopyPart{}, Reactions: []StoryCopyPart{}}
	rows, err := s.db.Query(ctx, `SELECT kind, title, url, publisher, author, published_at, body, kept, shortened,
		quoted_author, quoted_text, quoted_url FROM story_copy_parts WHERE copy_id = ? ORDER BY id`, id)
	if err != nil {
		return nil, fmt.Errorf("load story copy %d parts: %w", id, err)
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var part StoryCopyPart
		if err := rows.Scan(&kind, &part.Title, &part.URL, &part.Publisher, &part.Author, db.ScanNullTime(&part.PublishedAt),
			&part.Body, &part.Kept, &part.Shortened, &part.QuotedAuthor, &part.QuotedText, &part.QuotedURL); err != nil {
			return nil, err
		}
		switch kind {
		case "summary":
			out.Summary = part.Body
		case "source":
			out.Sources = append(out.Sources, part)
		default:
			out.Reactions = append(out.Reactions, part)
		}
	}
	return out, rows.Err()
}

// List returns copies newest first. With a query, it returns the copies that
// contain it, best match first, each with the passage that matched.
func (s *StoryCopyService) List(ctx context.Context, query string) ([]StoryCopySummary, error) {
	rows, err := s.db.Query(ctx, storyCopySummarySQL+` ORDER BY c.created_at DESC, c.id DESC`)
	if err != nil {
		return nil, fmt.Errorf("list story copies: %w", err)
	}
	defer rows.Close()
	all := []StoryCopySummary{}
	for rows.Next() {
		c, err := scanStoryCopySummary(rows)
		if err != nil {
			return nil, err
		}
		all = append(all, c)
	}
	if err := rows.Err(); err != nil || strings.TrimSpace(query) == "" {
		return all, err
	}

	found := []StoryCopySummary{}
	fts := db.FormatFTSQuery(query)
	if fts == "" {
		return found, nil
	}
	byID := make(map[int64]StoryCopySummary, len(all))
	for _, c := range all {
		byID[c.ID] = c
	}
	matches, err := s.db.Query(ctx, `SELECT p.copy_id, p.kind, p.title, p.author, p.url, snippet(story_copy_fts, -1, '', '', '…', 24)
		FROM story_copy_fts JOIN story_copy_parts p ON p.id = story_copy_fts.rowid
		WHERE story_copy_fts MATCH ? ORDER BY bm25(story_copy_fts), p.copy_id DESC, p.id LIMIT ?`, fts, storyCopyMatchLimit)
	if err != nil {
		return nil, fmt.Errorf("search story copies: %w", err)
	}
	defer matches.Close()
	for matches.Next() {
		var copyID int64
		var match StoryCopyMatch
		if err := matches.Scan(&copyID, &match.Kind, &match.Title, &match.Author, &match.URL, &match.Snippet); err != nil {
			return nil, err
		}
		if c, ok := byID[copyID]; ok {
			c.Match = &match
			found = append(found, c)
			delete(byID, copyID)
		}
	}
	return found, matches.Err()
}

// Delete removes one copy. The live story and other versions stay.
func (s *StoryCopyService) Delete(ctx context.Context, id int64) error {
	result, err := s.db.Exec(ctx, `DELETE FROM story_copies WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete story copy %d: %w", id, err)
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}
