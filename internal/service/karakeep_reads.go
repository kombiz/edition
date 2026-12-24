package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/obra/edition/internal/db"
)

// karakeepListFeedPath starts the path of every Karakeep list feed. In those
// feeds the article GUID is the bookmark ID.
const karakeepListFeedPath = "/api/v1/rss/lists/"

// readKarakeepFeedsSQL joins the articles of Karakeep list feeds. Its one
// argument is the address every such feed starts with. CROSS JOIN makes SQLite
// start from the few matching feeds.
const readKarakeepFeedsSQL = ` FROM feeds f CROSS JOIN articles a ON a.feed_id = f.id
	AND substr(f.url, 1, length(?1)) = ?1 AND a.read_story = 1 `

// KarakeepReadArchiver archives a page in Karakeep after the reader read it in
// Edition, and takes that back when the reader marks it unread. It compares
// stored state in the background, so reading never waits for Karakeep and
// anything that failed is tried again on the next pass.
type KarakeepReadArchiver struct {
	db         *db.DB
	karakeep   KarakeepExporter
	feedPrefix string
}

func NewKarakeepReadArchiver(d *db.DB, endpoint, apiKey string) *KarakeepReadArchiver {
	return &KarakeepReadArchiver{
		db:         d,
		karakeep:   newKarakeepExporter(endpoint, apiKey, ""),
		feedPrefix: endpoint + karakeepListFeedPath,
	}
}

// Run syncs every interval until ctx ends. It logs a problem once, not on
// every pass.
func (s *KarakeepReadArchiver) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	last := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		problem := ""
		if err := s.Sync(ctx); err != nil {
			problem = err.Error()
		}
		if ctx.Err() != nil || problem == last {
			continue
		}
		last = problem
		if problem == "" {
			slog.Info("Karakeep read archive recovered")
		} else {
			slog.Warn("Karakeep read archive will try again", "error", problem)
		}
	}
}

type karakeepPage struct {
	bookmarkID string
	articleID  int64
	state      string
}

// Sync makes one pass. A page that fails does not hold up the others, unless
// Karakeep cannot be reached at all. Errors never name a page.
func (s *KarakeepReadArchiver) Sync(ctx context.Context) error {
	read, err := s.pages(ctx, `
		SELECT a.guid, MIN(a.id), COALESCE(k.state, '')`+readKarakeepFeedsSQL+`
		LEFT JOIN karakeep_read_archives k ON k.bookmark_id = a.guid
		WHERE COALESCE(k.state, 'archiving') = 'archiving'
		GROUP BY a.guid`)
	if err != nil {
		return fmt.Errorf("list read pages: %w", err)
	}
	unread, err := s.pages(ctx, `
		SELECT k.bookmark_id, k.article_id, k.state
		FROM karakeep_read_archives k
		JOIN articles marked ON marked.id = k.article_id AND marked.read_story = 0
		WHERE k.bookmark_id NOT IN (SELECT a.guid`+readKarakeepFeedsSQL+`)`)
	if err != nil {
		return fmt.Errorf("list unread pages: %w", err)
	}

	var firstErr error
	for _, work := range []struct {
		pages []karakeepPage
		apply func(context.Context, karakeepPage) (int, error)
	}{{read, s.archive}, {unread, s.unarchive}} {
		for _, page := range work.pages {
			status, err := work.apply(ctx, page)
			if err == nil {
				continue
			}
			if firstErr == nil {
				firstErr = err
			}
			if status == 0 {
				return firstErr
			}
		}
	}
	return firstErr
}

func (s *KarakeepReadArchiver) pages(ctx context.Context, query string) ([]karakeepPage, error) {
	rows, err := s.db.Query(ctx, query, s.feedPrefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var pages []karakeepPage
	for rows.Next() {
		var page karakeepPage
		if err := rows.Scan(&page.bookmarkID, &page.articleID, &page.state); err != nil {
			return nil, err
		}
		pages = append(pages, page)
	}
	return pages, rows.Err()
}

func (s *KarakeepReadArchiver) archive(ctx context.Context, page karakeepPage) (int, error) {
	var bookmark struct {
		Archived *bool `json:"archived"`
	}
	status, err := s.karakeep.request(ctx, http.MethodGet, bookmarkPath(page.bookmarkID)+"?includeContent=false", nil, &bookmark)
	if status == http.StatusNotFound {
		return status, s.save(ctx, page, "kept")
	}
	if err != nil {
		return status, fmt.Errorf("read bookmark: %w", err)
	}
	if bookmark.Archived == nil {
		return status, errors.New("read bookmark: Karakeep did not say if it is archived")
	}
	if *bookmark.Archived {
		if page.state == "archiving" {
			// An earlier request worked but its reply was lost.
			return status, s.save(ctx, page, "archived")
		}
		return status, s.save(ctx, page, "kept")
	}
	if err := s.save(ctx, page, "archiving"); err != nil {
		return status, err
	}
	status, err = s.setArchived(ctx, page, true)
	if err != nil {
		// Karakeep refused, so any later archiving is the reader's own. Other
		// server errors can follow a saved change, because it queues work after.
		if (status >= 300 && status < 500) || status == http.StatusServiceUnavailable {
			return status, errors.Join(fmt.Errorf("archive bookmark: %w", err), s.forget(ctx, page))
		}
		return status, fmt.Errorf("archive bookmark: %w", err)
	}
	return status, s.save(ctx, page, "archived")
}

func (s *KarakeepReadArchiver) unarchive(ctx context.Context, page karakeepPage) (int, error) {
	status := http.StatusOK
	if page.state != "kept" {
		var err error
		status, err = s.setArchived(ctx, page, false)
		if err != nil && status != http.StatusNotFound {
			return status, fmt.Errorf("unarchive bookmark: %w", err)
		}
	}
	return status, s.forget(ctx, page)
}

func (s *KarakeepReadArchiver) setArchived(ctx context.Context, page karakeepPage, archived bool) (int, error) {
	return s.karakeep.request(ctx, http.MethodPatch, bookmarkPath(page.bookmarkID), map[string]bool{"archived": archived}, nil)
}

func (s *KarakeepReadArchiver) save(ctx context.Context, page karakeepPage, state string) error {
	if _, err := s.db.Exec(ctx, `
		INSERT INTO karakeep_read_archives (bookmark_id, article_id, state) VALUES (?, ?, ?)
		ON CONFLICT (bookmark_id) DO UPDATE SET article_id = excluded.article_id, state = excluded.state`,
		page.bookmarkID, page.articleID, state); err != nil {
		return fmt.Errorf("save Karakeep archive state: %w", err)
	}
	return nil
}

func (s *KarakeepReadArchiver) forget(ctx context.Context, page karakeepPage) error {
	if _, err := s.db.Exec(ctx, `DELETE FROM karakeep_read_archives WHERE bookmark_id = ?`, page.bookmarkID); err != nil {
		return fmt.Errorf("clear Karakeep archive state: %w", err)
	}
	return nil
}
