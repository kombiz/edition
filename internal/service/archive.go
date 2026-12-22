package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/obra/edition/internal/config"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

// ArchiveConfig controls where tracked living stories are exported.
type ArchiveConfig struct {
	Features          config.Features
	ArchiveDir        string
	FullText          bool
	KarakeepURL       string
	KarakeepAPIKey    string
	PublicURL         string
	Coverage          *CoverageService
	KarakeepMode      string
	WebhookURL        string
	WebhookSecret     string
	AllowPrivateFeeds bool
}

// ArchiveService builds living Markdown dossiers for story clusters and
// articles (including merged social voices) and keeps tracked items synced to
// the configured destinations.
type ArchiveService struct {
	db        *db.DB
	cfg       ArchiveConfig
	exporters []StoryExporter
	syncMu    sync.Mutex
}

// NewArchiveService builds an ArchiveService.
func NewArchiveService(d *db.DB, cfg ArchiveConfig) *ArchiveService {
	cfg.KarakeepURL = strings.TrimRight(strings.TrimSpace(cfg.KarakeepURL), "/")
	cfg.KarakeepAPIKey = strings.TrimSpace(cfg.KarakeepAPIKey)
	cfg.ArchiveDir = strings.TrimSpace(cfg.ArchiveDir)
	cfg.PublicURL = strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/")
	svc := &ArchiveService{db: d, cfg: cfg}
	if cfg.ArchiveDir != "" {
		svc.exporters = append(svc.exporters, MarkdownExporter{dir: cfg.ArchiveDir})
	}
	if svc.KarakeepConfigured() {
		svc.exporters = append(svc.exporters, newKarakeepExporter(cfg.KarakeepURL, cfg.KarakeepAPIKey, cfg.KarakeepMode))
	}
	if cfg.WebhookURL != "" {
		svc.exporters = append(svc.exporters, newWebhookExporter(cfg.WebhookURL, cfg.WebhookSecret, cfg.AllowPrivateFeeds))
	}
	return svc
}

func (s *ArchiveService) KarakeepConfigured() bool {
	return s.cfg.KarakeepURL != "" && s.cfg.KarakeepAPIKey != ""
}

type archiveSourceRow struct {
	id           int64
	title        string
	url          string
	canonicalURL string
	linkedURLs   []string
	author       string
	feedTitle    string
	publishedAt  time.Time
	excerpt      string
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
func (s *ArchiveService) BuildMarkdown(ctx context.Context, kind string, id int64) (*StoryBundle, error) {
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

		connectionColumns := `'', '[]'`
		if s.cfg.Features.StoryGraph {
			connectionColumns = `COALESCE(a.canonical_url, ''), a.linked_urls`
		}
		rows, err := s.db.Query(ctx, `SELECT a.id, a.title, a.url, COALESCE(a.author, ''), `+feedTitleColumn+`, a.published_at,
			COALESCE(NULLIF(a.extracted_text, ''), NULLIF(a.content_text, ''), ''), `+connectionColumns+`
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
			if err := rows.Scan(&src.id, &src.title, &src.url, &src.author, &src.feedTitle, db.ScanTime(&src.publishedAt), &rawText,
				&src.canonicalURL, db.ScanStringSlice(&src.linkedURLs)); err != nil {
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

	voices, err := s.loadAllVoices(ctx, kind, id, 200)
	if err != nil {
		return nil, err
	}

	if firstPublished.IsZero() {
		firstPublished = time.Now().UTC()
	}
	filename := fmt.Sprintf("%s-%s-%s-%d.md", firstPublished.UTC().Format("2006-01-02"), slugifyArchiveTitle(headline), kind, id)

	aiHeadline, aiTags, err := loadStoryEnrichment(ctx, s.db, s.cfg.Features, kind, id)
	if err != nil {
		return nil, err
	}
	if aiHeadline != "" {
		headline = aiHeadline
	}

	related := s.previousCoverage(ctx, kind, id)
	var connections []SourceConnection
	if s.cfg.Features.StoryGraph && kind == "cluster" {
		connections = archiveSourceConnections(sources)
	}
	body := renderStoryBody(headline, overviewMD, sources, voices, related, connections, s.cfg.FullText)
	bundle := &StoryBundle{
		StoryMarkdown: model.StoryMarkdown{
			Kind:        kind,
			ID:          id,
			Title:       headline,
			Filename:    filename,
			Summary:     truncateExcerpt(overviewMD, 500),
			Topics:      topicNames,
			SourceCount: len(sources),
			VoiceCount:  len(voices),
		},
		AITags:            aiTags,
		Sources:           make([]StoryLink, 0, len(sources)),
		SocialVoices:      make([]StoryLink, 0, len(voices)),
		RelatedCoverage:   related,
		SourceConnections: connections,
	}
	for _, src := range sources {
		bundle.Sources = append(bundle.Sources, StoryLink{Title: src.title, URL: src.url})
	}
	for _, voice := range voices {
		title := voice.displayName
		if title == "" {
			title = voice.handle
		}
		bundle.SocialVoices = append(bundle.SocialVoices, StoryLink{Title: title, URL: voice.postURL})
	}
	if s.cfg.Features.AITags {
		bundle.Tags = bundle.exportTags()
	}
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
	if s.cfg.PublicURL != "" {
		fmt.Fprintf(&doc, "edition_url: %q\n", s.cfg.PublicURL)
	}
	if len(bundle.Tags) == 0 {
		doc.WriteString("tags: [edition-story]\n")
	} else {
		quoted := make([]string, len(bundle.Tags))
		for i, tag := range bundle.Tags {
			quoted[i] = fmt.Sprintf("%q", tag)
		}
		fmt.Fprintf(&doc, "tags: [%s]\n", strings.Join(quoted, ", "))
	}
	// Hash the stable bundle, including topics and structured links, separately
	// from the timestamp added to the rendered Markdown.
	bundle.Markdown = doc.String() + "---\n\n" + body
	stable, err := json.Marshal(bundle)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(stable)
	bundle.ContentHash = hex.EncodeToString(sum[:])
	fmt.Fprintf(&doc, "last_updated: %q\n", time.Now().UTC().Format(time.RFC3339))
	doc.WriteString("---\n\n")
	doc.WriteString(body)
	bundle.Markdown = doc.String()
	return bundle, nil
}

func (s *ArchiveService) previousCoverage(ctx context.Context, kind string, id int64) []StoryLink {
	links := []StoryLink{}
	if s.cfg.Coverage == nil {
		return links
	}
	var coverage *model.PreviousCoverage
	var err error
	if kind == "cluster" {
		coverage, err = s.cfg.Coverage.GetClusterPreviousCoverage(ctx, id, false)
	} else {
		coverage, err = s.cfg.Coverage.GetArticlePreviousCoverage(ctx, id, false)
	}
	if err != nil {
		return links
	}
	for _, item := range coverage.Items {
		if item.URL != "" {
			links = append(links, StoryLink{Title: item.Headline, URL: item.URL})
		}
	}
	return links
}

// loadAllVoices returns the unmuted posts attached to a story, best first. A
// negative limit returns all of them.
func (s *ArchiveService) loadAllVoices(ctx context.Context, kind string, id int64, limit int) ([]archiveVoiceRow, error) {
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
			ORDER BY sa.is_followed DESC, (sp.like_count + sp.repost_count * 2) DESC, sp.posted_at DESC, sp.id DESC
			LIMIT ?`
		args = []any{id, id, limit}
	} else {
		query = `SELECT DISTINCT sa.handle, COALESCE(sa.display_name, ''), sp.platform, sp.post_url,
			COALESCE(sp.text, ''), COALESCE(sp.quoted_text, ''), COALESCE(sp.quoted_url, ''), COALESCE(sp.quoted_author_handle, ''),
			sa.is_followed, sp.like_count, sp.repost_count, sp.reply_count, sp.posted_at
			FROM social_post_attachments spa
			JOIN social_posts sp ON sp.id = spa.social_post_id
			JOIN social_accounts sa ON sa.id = sp.author_id
			WHERE sa.muted = 0 AND spa.article_id = ?
			ORDER BY sa.is_followed DESC, (sp.like_count + sp.repost_count * 2) DESC, sp.posted_at DESC, sp.id DESC
			LIMIT ?`
		args = []any{id, limit}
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

func renderStoryBody(headline, overviewMD string, sources []archiveSourceRow, voices []archiveVoiceRow, related []StoryLink, connections []SourceConnection, fullText bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", strings.TrimSpace(headline))
	if trimmed := strings.TrimSpace(overviewMD); trimmed != "" {
		b.WriteString("## Summary\n\n")
		b.WriteString(trimmed)
		b.WriteString("\n\n")
	}

	if len(connections) > 0 {
		b.WriteString("## Links between sources\n\n")
		for _, connection := range connections {
			fmt.Fprintf(&b, "- %s links to %s\n", connectionMarkdownLink(connection.From), connectionMarkdownLink(connection.To))
		}
		b.WriteString("\n")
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
			for _, line := range strings.Split(src.excerpt, "\n") {
				fmt.Fprintf(&b, "  > %s\n", line)
			}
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
	if len(related) > 0 {
		b.WriteString("\n## Previous coverage\n\n")
		for _, link := range related {
			fmt.Fprintf(&b, "- [%s](%s)\n", escapeMarkdownLinkText(link.Title), link.URL)
		}
	}
	return b.String()
}

// Track marks a story cluster or article as tracked and immediately syncs its
// living Markdown file and Karakeep note.
func (s *ArchiveService) Track(ctx context.Context, kind string, id int64) (*model.TrackedStory, error) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()

	bundle, err := s.BuildMarkdown(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	// Retention may have removed the target while the dossier was built.
	table := "articles"
	if kind == "cluster" {
		table = "story_clusters"
	}
	result, err := s.db.Exec(ctx, `INSERT INTO tracked_stories (kind, target_id, title, filename, updated_at)
		SELECT ?, ?, ?, ?, ? FROM `+table+` WHERE id = ?
		ON CONFLICT(kind, target_id) DO UPDATE SET title = excluded.title, updated_at = excluded.updated_at`,
		kind, id, bundle.Title, bundle.Filename, db.Now(), id)
	if err != nil {
		return nil, fmt.Errorf("track story %s:%d: %w", kind, id, err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrNotFound
	}
	return s.syncBundle(ctx, bundle, true)
}

// Untrack stops auto-syncing a story without deleting already-saved Markdown or
// Karakeep notes.
func (s *ArchiveService) Untrack(ctx context.Context, kind string, id int64) error {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	return s.untrack(ctx, kind, id)
}

func (s *ArchiveService) untrack(ctx context.Context, kind string, id int64) error {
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

// Enrich implements StreamEnricher by marking the items that are tracked.
func (s *ArchiveService) Enrich(ctx context.Context, items []model.StreamItem) error {
	if len(items) == 0 {
		return nil
	}
	rows, err := s.db.Query(ctx, `SELECT kind, target_id FROM tracked_stories`)
	if err != nil {
		return fmt.Errorf("load tracked flags: %w", err)
	}
	defer rows.Close()
	tracked := make(map[string]struct{})
	for rows.Next() {
		var kind string
		var id int64
		if err := rows.Scan(&kind, &id); err != nil {
			return err
		}
		tracked[fmt.Sprintf("%s:%d", kind, id)] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range items {
		if _, ok := tracked[fmt.Sprintf("%s:%d", items[i].Kind, items[i].ID)]; ok {
			items[i].IsTracked = true
		}
	}
	return nil
}

// SyncAll refreshes tracked stories and retries incomplete exports.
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
				continue
			}
			slog.Warn("sync tracked story failed", "kind", item.Kind, "id", item.ID, "error", err)
			continue
		}
		syncedCount++
	}
	return syncedCount, nil
}

// SyncOne rebuilds and pushes a tracked story to its configured exporters.
func (s *ArchiveService) SyncOne(ctx context.Context, kind string, id int64, force bool) (*model.TrackedStory, error) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()

	bundle, err := s.BuildMarkdown(ctx, kind, id)
	if errors.Is(err, ErrNotFound) {
		return nil, errors.Join(err, s.untrack(ctx, kind, id))
	}
	if err != nil {
		return nil, err
	}
	return s.syncBundle(ctx, bundle, force)
}

func (s *ArchiveService) syncBundle(ctx context.Context, bundle *StoryBundle, force bool) (*model.TrackedStory, error) {
	var filename, bookmarkID, listID, rawState string
	err := s.db.QueryRow(ctx, `SELECT filename, karakeep_bookmark_id, karakeep_list_id, exporter_state
		FROM tracked_stories WHERE kind = ? AND target_id = ?`, bundle.Kind, bundle.ID).
		Scan(&filename, &bookmarkID, &listID, &rawState)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	states := make(map[string]ExporterState)
	if err := json.Unmarshal([]byte(rawState), &states); err != nil {
		return nil, fmt.Errorf("read exporter state: %w", err)
	}
	if filename != "" {
		bundle.Filename = filename
	}
	karakeep := states["karakeep"]
	karakeep.BookmarkID, karakeep.ListID = bookmarkID, listID
	states["karakeep"] = karakeep

	var syncErrs []string
	for _, exporter := range s.exporters {
		name := exporter.Name()
		state := states[name]
		if force {
			state.ContentHash = ""
		}
		state, err = exporter.Sync(ctx, *bundle, state)
		if err != nil {
			syncErrs = append(syncErrs, name+": "+err.Error())
		}
		states[name] = state
	}
	raw, err := json.Marshal(states)
	if err != nil {
		return nil, err
	}
	lastErr := strings.Join(syncErrs, "; ")
	now := time.Now().UTC()
	nowStr := db.FormatTime(now)
	karakeep = states["karakeep"]

	// Save provider IDs returned before a later failure, even if the initiating
	// request disconnected. The next sync can resume from those IDs.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, err := s.db.Exec(saveCtx, `UPDATE tracked_stories
		SET title = ?, filename = ?, content_hash = ?, karakeep_bookmark_id = ?, karakeep_list_id = ?,
			exporter_state = ?, last_synced_at = ?, last_error = ?, updated_at = ?
		WHERE kind = ? AND target_id = ?`, bundle.Title, bundle.Filename, bundle.ContentHash,
		karakeep.BookmarkID, karakeep.ListID, string(raw), nowStr, lastErr, nowStr, bundle.Kind, bundle.ID); err != nil {
		return nil, err
	}

	return &model.TrackedStory{
		Kind:               bundle.Kind,
		ID:                 bundle.ID,
		Title:              bundle.Title,
		Filename:           bundle.Filename,
		KarakeepBookmarkID: karakeep.BookmarkID,
		KarakeepConfigured: s.KarakeepConfigured(),
		LastSyncedAt:       &now,
		LastError:          lastErr,
		SourceCount:        bundle.SourceCount,
		VoiceCount:         bundle.VoiceCount,
	}, nil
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
		const maxRunes = 100_000
		raw = strings.TrimSpace(raw)
		count := 0
		for offset := range raw {
			if count == maxRunes {
				raw = strings.TrimSpace(raw[:offset]) + "…"
				break
			}
			count++
		}
		return strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n")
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
