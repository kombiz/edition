package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

// ArchiveConfig controls where tracked living stories are exported.
type ArchiveConfig struct {
	ArchiveDir     string
	FullText       bool
	KarakeepURL    string
	KarakeepAPIKey string
	PublicURL      string
}

// ArchiveService builds living Markdown dossiers for story clusters and
// articles (including merged social voices) and keeps tracked items synced to
// disk and Karakeep.
type ArchiveService struct {
	db     *db.DB
	cfg    ArchiveConfig
	client *http.Client
	syncMu sync.Mutex
}

// NewArchiveService builds an ArchiveService.
func NewArchiveService(d *db.DB, cfg ArchiveConfig) *ArchiveService {
	cfg.KarakeepURL = strings.TrimRight(strings.TrimSpace(cfg.KarakeepURL), "/")
	cfg.KarakeepAPIKey = strings.TrimSpace(cfg.KarakeepAPIKey)
	cfg.ArchiveDir = strings.TrimSpace(cfg.ArchiveDir)
	cfg.PublicURL = strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/")
	return &ArchiveService{
		db:     d,
		cfg:    cfg,
		client: &http.Client{Timeout: 30 * time.Second},
	}
}

func (s *ArchiveService) KarakeepConfigured() bool {
	return s.cfg.KarakeepURL != "" && s.cfg.KarakeepAPIKey != ""
}

type archiveSourceRow struct {
	id          int64
	title       string
	url         string
	author      string
	feedTitle   string
	publishedAt time.Time
	excerpt     string
}

type archiveVoiceRow struct {
	handle       string
	displayName  string
	platform     string
	postURL      string
	text         string
	quotedText   string
	quotedURL    string
	quotedAuthor string
	isFollowed   bool
	likeCount    int
	repostCount  int
	replyCount   int
	postedAt     time.Time
}

// BuildMarkdown renders the current living Markdown document for one story
// cluster or standalone article, including all attached social voices.
func (s *ArchiveService) BuildMarkdown(ctx context.Context, kind string, id int64) (*model.StoryMarkdown, error) {
	if (kind != "cluster" && kind != "article") || id <= 0 {
		return nil, ErrInvalidInput
	}

	var headline, overviewMD string
	var firstPublished time.Time
	var sources []archiveSourceRow
	var topicNames []string

	if kind == "cluster" {
		err := s.db.QueryRow(ctx,
			`SELECT headline, COALESCE(overview_md, ''), last_published_at FROM story_clusters WHERE id = ?`, id).
			Scan(&headline, &overviewMD, db.ScanTime(&firstPublished))
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("load cluster %d: %w", id, err)
		}

		rows, err := s.db.Query(ctx, `SELECT a.id, a.title, a.url, COALESCE(a.author, ''), `+feedTitleColumn+`, a.published_at,
			COALESCE(NULLIF(a.extracted_text, ''), NULLIF(a.content_text, ''), '')
			FROM story_cluster_articles sca
			JOIN articles a ON a.id = sca.article_id
			JOIN feeds f ON f.id = a.feed_id
			WHERE sca.cluster_id = ?
			ORDER BY a.published_at DESC, a.id DESC`, id)
		if err != nil {
			return nil, fmt.Errorf("load cluster %d sources: %w", id, err)
		}
		defer rows.Close()
		for rows.Next() {
			var src archiveSourceRow
			var rawText string
			if err := rows.Scan(&src.id, &src.title, &src.url, &src.author, &src.feedTitle, db.ScanTime(&src.publishedAt), &rawText); err != nil {
				return nil, err
			}
			src.excerpt = s.sourceText(rawText)
			sources = append(sources, src)
			if firstPublished.IsZero() || src.publishedAt.Before(firstPublished) {
				firstPublished = src.publishedAt
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}

		tRows, err := s.db.Query(ctx, `SELECT DISTINCT t.name
			FROM story_cluster_articles sca
			JOIN article_topics at ON at.article_id = sca.article_id
			JOIN topics t ON t.id = at.topic_id
			WHERE sca.cluster_id = ? AND t.status = 'active'
			ORDER BY t.name ASC`, id)
		if err == nil {
			defer tRows.Close()
			for tRows.Next() {
				var name string
				if err := tRows.Scan(&name); err == nil {
					topicNames = append(topicNames, name)
				}
			}
		}
	} else {
		var src archiveSourceRow
		var rawText string
		err := s.db.QueryRow(ctx, `SELECT a.id, a.title, a.url, COALESCE(a.author, ''), `+feedTitleColumn+`, a.published_at,
			COALESCE(NULLIF(a.extracted_text, ''), NULLIF(a.content_text, ''), '')
			FROM articles a
			JOIN feeds f ON f.id = a.feed_id
			WHERE a.id = ?`, id).
			Scan(&src.id, &src.title, &src.url, &src.author, &src.feedTitle, db.ScanTime(&src.publishedAt), &rawText)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("load article %d: %w", id, err)
		}
		headline = src.title
		firstPublished = src.publishedAt
		overviewMD = truncateExcerpt(rawText, 1200)
		src.excerpt = s.sourceText(rawText)
		sources = []archiveSourceRow{src}

		tRows, err := s.db.Query(ctx, `SELECT DISTINCT t.name
			FROM article_topics at
			JOIN topics t ON t.id = at.topic_id
			WHERE at.article_id = ? AND t.status = 'active'
			ORDER BY t.name ASC`, id)
		if err == nil {
			defer tRows.Close()
			for tRows.Next() {
				var name string
				if err := tRows.Scan(&name); err == nil {
					topicNames = append(topicNames, name)
				}
			}
		}
	}

	voices, err := s.loadAllVoices(ctx, kind, id)
	if err != nil {
		return nil, err
	}

	if firstPublished.IsZero() {
		firstPublished = time.Now().UTC()
	}
	filename := fmt.Sprintf("%s-%s-%s-%d.md", firstPublished.UTC().Format("2006-01-02"), slugifyArchiveTitle(headline), kind, id)

	body := renderStoryBody(headline, overviewMD, sources, voices, s.cfg.FullText)
	sum := sha256.Sum256([]byte(body))
	contentHash := hex.EncodeToString(sum[:])

	nowISO := time.Now().UTC().Format(time.RFC3339)
	var doc strings.Builder
	doc.WriteString("---\n")
	fmt.Fprintf(&doc, "edition_story: %q\n", fmt.Sprintf("%s:%d", kind, id))
	fmt.Fprintf(&doc, "title: %q\n", headline)
	if len(topicNames) > 0 {
		quoted := make([]string, len(topicNames))
		for i, t := range topicNames {
			quoted[i] = fmt.Sprintf("%q", t)
		}
		fmt.Fprintf(&doc, "topics: [%s]\n", strings.Join(quoted, ", "))
	}
	fmt.Fprintf(&doc, "sources_count: %d\n", len(sources))
	fmt.Fprintf(&doc, "social_voices_count: %d\n", len(voices))
	fmt.Fprintf(&doc, "first_published: %q\n", firstPublished.UTC().Format(time.RFC3339))
	fmt.Fprintf(&doc, "last_updated: %q\n", nowISO)
	if s.cfg.PublicURL != "" {
		fmt.Fprintf(&doc, "edition_url: %q\n", s.cfg.PublicURL)
	}
	doc.WriteString("tags: [edition-story]\n")
	doc.WriteString("---\n\n")
	doc.WriteString(body)

	return &model.StoryMarkdown{
		Kind:        kind,
		ID:          id,
		Title:       headline,
		Filename:    filename,
		Summary:     truncateExcerpt(overviewMD, 500),
		Markdown:    doc.String(),
		ContentHash: contentHash,
		Topics:      topicNames,
		SourceCount: len(sources),
		VoiceCount:  len(voices),
	}, nil
}

func (s *ArchiveService) loadAllVoices(ctx context.Context, kind string, id int64) ([]archiveVoiceRow, error) {
	var query string
	var args []any
	if kind == "cluster" {
		query = `SELECT DISTINCT sa.handle, COALESCE(sa.display_name, ''), sp.platform, sp.post_url,
			COALESCE(sp.text, ''), COALESCE(sp.quoted_text, ''), COALESCE(sp.quoted_url, ''), COALESCE(sp.quoted_author_handle, ''),
			sa.is_followed, sp.like_count, sp.repost_count, sp.reply_count, sp.posted_at
			FROM social_post_attachments spa
			JOIN social_posts sp ON sp.id = spa.social_post_id
			JOIN social_accounts sa ON sa.id = sp.author_id
			LEFT JOIN story_cluster_articles sca ON sca.article_id = spa.article_id
			WHERE sa.muted = 0 AND (spa.cluster_id = ? OR sca.cluster_id = ?)
			ORDER BY sa.is_followed DESC, (sp.like_count + sp.repost_count * 2) DESC, sp.posted_at DESC
			LIMIT 200`
		args = []any{id, id}
	} else {
		query = `SELECT DISTINCT sa.handle, COALESCE(sa.display_name, ''), sp.platform, sp.post_url,
			COALESCE(sp.text, ''), COALESCE(sp.quoted_text, ''), COALESCE(sp.quoted_url, ''), COALESCE(sp.quoted_author_handle, ''),
			sa.is_followed, sp.like_count, sp.repost_count, sp.reply_count, sp.posted_at
			FROM social_post_attachments spa
			JOIN social_posts sp ON sp.id = spa.social_post_id
			JOIN social_accounts sa ON sa.id = sp.author_id
			WHERE sa.muted = 0 AND spa.article_id = ?
			ORDER BY sa.is_followed DESC, (sp.like_count + sp.repost_count * 2) DESC, sp.posted_at DESC
			LIMIT 200`
		args = []any{id}
	}

	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("load voices for %s:%d: %w", kind, id, err)
	}
	defer rows.Close()

	voices := make([]archiveVoiceRow, 0)
	for rows.Next() {
		var v archiveVoiceRow
		var followed int
		if err := rows.Scan(
			&v.handle, &v.displayName, &v.platform, &v.postURL,
			&v.text, &v.quotedText, &v.quotedURL, &v.quotedAuthor,
			&followed, &v.likeCount, &v.repostCount, &v.replyCount, db.ScanTime(&v.postedAt),
		); err != nil {
			return nil, err
		}
		v.isFollowed = followed == 1
		voices = append(voices, v)
	}
	return voices, rows.Err()
}

func writeArchiveVoice(b *strings.Builder, v archiveVoiceRow) {
	who := "@" + strings.TrimPrefix(v.handle, "@")
	if v.displayName != "" && !strings.EqualFold(v.displayName, v.handle) {
		who = fmt.Sprintf("%s (%s)", v.displayName, who)
	}
	ts := v.postedAt.UTC().Format("2006-01-02 15:04 UTC")
	stats := fmt.Sprintf("%d likes · %d reposts", v.likeCount, v.repostCount)
	if v.postURL != "" {
		fmt.Fprintf(b, "- **%s** · [%s](%s) · %s\n", who, ts, v.postURL, stats)
	} else {
		fmt.Fprintf(b, "- **%s** · %s · %s\n", who, ts, stats)
	}
	if txt := strings.TrimSpace(v.text); txt != "" {
		for _, line := range strings.Split(txt, "\n") {
			fmt.Fprintf(b, "  > %s\n", strings.TrimSpace(line))
		}
	}
	if qt := strings.TrimSpace(v.quotedText); qt != "" {
		qa := v.quotedAuthor
		if qa != "" {
			qa = "@" + strings.TrimPrefix(qa, "@") + ": "
		}
		fmt.Fprintf(b, "  > _Quote %s%s_\n", qa, strings.ReplaceAll(qt, "\n", " "))
	}
}

func renderStoryBody(headline, overviewMD string, sources []archiveSourceRow, voices []archiveVoiceRow, fullText bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", strings.TrimSpace(headline))
	if trimmed := strings.TrimSpace(overviewMD); trimmed != "" {
		b.WriteString("## Summary\n\n")
		b.WriteString(trimmed)
		b.WriteString("\n\n")
	}

	var followedVoices, widerVoices []archiveVoiceRow
	for _, v := range voices {
		if v.isFollowed {
			followedVoices = append(followedVoices, v)
		} else {
			widerVoices = append(widerVoices, v)
		}
	}

	if len(followedVoices) > 0 {
		fmt.Fprintf(&b, "## Social reactions — followed voices (%d)\n\n", len(followedVoices))
		for _, v := range followedVoices {
			writeArchiveVoice(&b, v)
		}
		b.WriteString("\n")
	}

	fmt.Fprintf(&b, "## Sources (%d)\n\n", len(sources))
	const detailedSourceLimit = 15
	for i, src := range sources {
		title := strings.TrimSpace(src.title)
		if title == "" {
			title = src.url
		}
		meta := make([]string, 0, 3)
		if src.feedTitle != "" {
			meta = append(meta, src.feedTitle)
		}
		if src.author != "" {
			meta = append(meta, src.author)
		}
		if !src.publishedAt.IsZero() {
			meta = append(meta, src.publishedAt.UTC().Format("2006-01-02 15:04 UTC"))
		}
		fmt.Fprintf(&b, "- **[%s](%s)**", escapeMarkdownLinkText(title), src.url)
		if len(meta) > 0 {
			fmt.Fprintf(&b, " — %s", strings.Join(meta, " · "))
		}
		b.WriteString("\n")
		if (fullText || i < detailedSourceLimit) && src.excerpt != "" {
			fmt.Fprintf(&b, "  > %s\n", strings.ReplaceAll(src.excerpt, "\n", " "))
		}
	}
	b.WriteString("\n")

	if len(widerVoices) > 0 {
		fmt.Fprintf(&b, "## Wider social reactions (%d)\n\n", len(widerVoices))
		for _, v := range widerVoices {
			writeArchiveVoice(&b, v)
		}
	} else if len(followedVoices) == 0 {
		b.WriteString("## Social reactions (0)\n\n_No social posts attached yet._\n")
	}
	return b.String()
}

// Track marks a story cluster or article as tracked and immediately syncs its
// living Markdown file and Karakeep note.
func (s *ArchiveService) Track(ctx context.Context, kind string, id int64) (*model.TrackedStory, error) {
	doc, err := s.BuildMarkdown(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	now := db.Now()
	if _, err := s.db.Exec(ctx, `INSERT INTO tracked_stories (kind, target_id, title, filename, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(kind, target_id) DO UPDATE SET title = excluded.title, updated_at = excluded.updated_at`,
		kind, id, doc.Title, doc.Filename, now); err != nil {
		return nil, fmt.Errorf("track story %s:%d: %w", kind, id, err)
	}
	return s.SyncOne(ctx, kind, id, true)
}

// Untrack stops auto-syncing a story without deleting already-saved Markdown or
// Karakeep notes.
func (s *ArchiveService) Untrack(ctx context.Context, kind string, id int64) error {
	if (kind != "cluster" && kind != "article") || id <= 0 {
		return ErrInvalidInput
	}
	_, err := s.db.Exec(ctx, `DELETE FROM tracked_stories WHERE kind = ? AND target_id = ?`, kind, id)
	return err
}

// ListTracked returns all currently tracked living stories.
func (s *ArchiveService) ListTracked(ctx context.Context) ([]model.TrackedStory, error) {
	rows, err := s.db.Query(ctx, `SELECT kind, target_id, title, filename, karakeep_bookmark_id, last_synced_at, last_error
		FROM tracked_stories ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.TrackedStory, 0)
	for rows.Next() {
		var item model.TrackedStory
		var synced sql.NullString
		if err := rows.Scan(&item.Kind, &item.ID, &item.Title, &item.Filename, &item.KarakeepBookmarkID, &synced, &item.LastError); err != nil {
			return nil, err
		}
		item.KarakeepConfigured = s.KarakeepConfigured()
		if synced.Valid && synced.String != "" {
			if t, err := db.ParseTime(synced.String); err == nil {
				item.LastSyncedAt = &t
			}
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// SyncAll refreshes every tracked story whose content changed (or whose
// Karakeep bookmark has not yet been created).
func (s *ArchiveService) SyncAll(ctx context.Context) (int, error) {
	items, err := s.ListTracked(ctx)
	if err != nil {
		return 0, err
	}
	syncedCount := 0
	for _, item := range items {
		if ctx.Err() != nil {
			return syncedCount, ctx.Err()
		}
		if _, err := s.SyncOne(ctx, item.Kind, item.ID, false); err != nil {
			if errors.Is(err, ErrNotFound) {
				slog.Info("untracking deleted story", "kind", item.Kind, "id", item.ID)
				_ = s.Untrack(ctx, item.Kind, item.ID)
				continue
			}
			slog.Warn("sync tracked story failed", "kind", item.Kind, "id", item.ID, "error", err)
			continue
		}
		syncedCount++
	}
	return syncedCount, nil
}

// SyncOne rebuilds and pushes one tracked story to disk and Karakeep when its
// content changed (or when force is true).
func (s *ArchiveService) SyncOne(ctx context.Context, kind string, id int64, force bool) (*model.TrackedStory, error) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()

	var existingFilename, existingHash, bookmarkID string
	var existingSynced sql.NullString
	err := s.db.QueryRow(ctx, `SELECT filename, content_hash, karakeep_bookmark_id, last_synced_at
		FROM tracked_stories WHERE kind = ? AND target_id = ?`, kind, id).
		Scan(&existingFilename, &existingHash, &bookmarkID, &existingSynced)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	doc, err := s.BuildMarkdown(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	// Preserve stable filename once assigned so Obsidian links never break.
	filename := existingFilename
	if filename == "" {
		filename = doc.Filename
	}

	needsDisk := force || existingHash != doc.ContentHash
	if !needsDisk && s.cfg.ArchiveDir != "" {
		if _, statErr := os.Stat(filepath.Join(s.cfg.ArchiveDir, filename)); statErr != nil {
			needsDisk = true
		}
	}
	needsKarakeep := s.KarakeepConfigured() && (force || existingHash != doc.ContentHash || bookmarkID == "")

	var syncErrs []string
	var diskErr, karakeepErr error
	if needsDisk && s.cfg.ArchiveDir != "" {
		if diskErr = writeFileAtomic(filepath.Join(s.cfg.ArchiveDir, filename), []byte(doc.Markdown)); diskErr != nil {
			syncErrs = append(syncErrs, "disk: "+diskErr.Error())
		}
	}

	if needsKarakeep {
		var newID string
		newID, karakeepErr = s.upsertKarakeep(ctx, bookmarkID, doc)
		if karakeepErr != nil {
			syncErrs = append(syncErrs, "karakeep: "+karakeepErr.Error())
		} else if newID != "" {
			bookmarkID = newID
		}
	}

	lastErr := strings.Join(syncErrs, "; ")
	now := time.Now().UTC()
	nowStr := db.FormatTime(now)
	newHash := doc.ContentHash
	if diskErr != nil || (karakeepErr != nil && bookmarkID != "") {
		// Keep previous hash when disk failed or a Karakeep in-place update
		// failed so the next tick retries; when bookmarkID is still empty,
		// needsKarakeep retries Karakeep without rewriting disk every tick.
		newHash = existingHash
	}

	if _, err := s.db.Exec(ctx, `UPDATE tracked_stories
		SET title = ?, filename = ?, content_hash = ?, karakeep_bookmark_id = ?, last_synced_at = ?, last_error = ?, updated_at = ?
		WHERE kind = ? AND target_id = ?`,
		doc.Title, filename, newHash, bookmarkID, nowStr, lastErr, nowStr, kind, id); err != nil {
		return nil, err
	}

	return &model.TrackedStory{
		Kind:               kind,
		ID:                 id,
		Title:              doc.Title,
		Filename:           filename,
		KarakeepBookmarkID: bookmarkID,
		KarakeepConfigured: s.KarakeepConfigured(),
		LastSyncedAt:       &now,
		LastError:          lastErr,
		SourceCount:        doc.SourceCount,
		VoiceCount:         doc.VoiceCount,
	}, nil
}

func (s *ArchiveService) upsertKarakeep(ctx context.Context, bookmarkID string, doc *model.StoryMarkdown) (string, error) {
	if bookmarkID != "" {
		patchPayload := map[string]any{
			"title":   truncateExcerpt(doc.Title, 240),
			"text":    doc.Markdown,
			"summary": doc.Summary,
		}
		status, err := s.karakeepRequest(ctx, http.MethodPatch, "/api/v1/bookmarks/"+bookmarkID, patchPayload, nil)
		if err == nil {
			return bookmarkID, nil
		}
		if status != http.StatusNotFound {
			return bookmarkID, err
		}
		// Bookmark was deleted in Karakeep; recreate below.
	}

	createPayload := map[string]any{
		"type":    "text",
		"title":   truncateExcerpt(doc.Title, 240),
		"text":    doc.Markdown,
		"summary": doc.Summary,
	}
	var created struct {
		ID string `json:"id"`
	}
	if _, err := s.karakeepRequest(ctx, http.MethodPost, "/api/v1/bookmarks", createPayload, &created); err != nil {
		return "", err
	}
	if created.ID == "" {
		return "", errors.New("karakeep returned empty bookmark id")
	}

	tags := []map[string]string{{"tagName": "edition-story"}}
	for _, topic := range doc.Topics {
		if slug := slugifyArchiveTitle(topic); slug != "" {
			tags = append(tags, map[string]string{"tagName": slug})
		}
	}
	// Tagging failure is non-fatal; bookmark itself was created.
	if _, err := s.karakeepRequest(ctx, http.MethodPost, "/api/v1/bookmarks/"+created.ID+"/tags", map[string]any{"tags": tags}, nil); err != nil {
		slog.Warn("attach karakeep tags failed", "bookmark_id", created.ID, "error", err)
	}
	return created.ID, nil
}

func (s *ArchiveService) karakeepRequest(ctx context.Context, method, path string, payload any, out any) (int, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, method, s.cfg.KarakeepURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.cfg.KarakeepAPIKey)

	resp, err := s.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(respBody))
		if len(snippet) > 200 {
			snippet = snippet[:200]
		}
		return resp.StatusCode, fmt.Errorf("HTTP %d: %s", resp.StatusCode, snippet)
	}
	if out != nil {
		if err := json.Unmarshal(respBody, out); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}

// RunLoop periodically refreshes all tracked stories so newly added articles
// and social voices propagate automatically.
func (s *ArchiveService) RunLoop(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 15 * time.Minute
	}
	startup := time.NewTimer(5 * time.Second)
	defer startup.Stop()
	select {
	case <-ctx.Done():
		return
	case <-startup.C:
		if _, err := s.SyncAll(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("startup tracked story sync failed", "error", err)
		}
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := s.SyncAll(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("periodic tracked story sync failed", "error", err)
			}
		}
	}
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".edition-story-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, path)
}

func slugifyArchiveTitle(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
		if b.Len() >= 56 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "story"
	}
	return out
}

func (s *ArchiveService) sourceText(raw string) string {
	if s.cfg.FullText {
		return truncateExcerpt(raw, 100_000)
	}
	return truncateExcerpt(raw, 360)
}

func truncateExcerpt(s string, maxRunes int) string {
	cleaned := strings.Join(strings.Fields(s), " ")
	r := []rune(cleaned)
	if len(r) <= maxRunes {
		return cleaned
	}
	return strings.TrimSpace(string(r[:maxRunes])) + "…"
}

func escapeMarkdownLinkText(s string) string {
	s = strings.ReplaceAll(s, "[", "\\[")
	s = strings.ReplaceAll(s, "]", "\\]")
	return s
}
