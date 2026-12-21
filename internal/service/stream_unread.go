package service

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

// A cursor names an immutable position, so a retry (or another tab) cannot
// consume it. Keep the last 32 positions for at most an hour. Even if each
// has a distinct window, this holds at most 32 * 2 * 2,000 story keys.
// Never retain article content or an open database transaction.
type unreadCursors struct {
	mu    sync.Mutex
	next  int
	slots [32]unreadScan
}

type unreadScan struct {
	token              string
	expires            time.Time
	query              model.StreamQuery
	articles, clusters unreadSource
	pending            []trackedStoryKey
	more               bool
}

type unreadSource struct {
	maxID int64
	stamp string
	id    int64
}

func (c *unreadCursors) save(scan unreadScan) string {
	scan.token = "u." + rand.Text()
	scan.expires = time.Now().Add(time.Hour)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.slots[c.next] = scan
	c.next = (c.next + 1) % len(c.slots)
	return scan.token
}

func (s *StreamService) beginUnread(ctx context.Context, q model.StreamQuery) (unreadScan, error) {
	token := q.Cursor
	q.Cursor, q.Limit = "", 0
	if token != "" {
		if !strings.HasPrefix(token, "u.") {
			// An older reader may still have an offset from before deployment.
			if _, err := decodeStreamCursor(token); err != nil {
				return unreadScan{}, err
			}
			return unreadScan{}, ErrStreamCursor
		}
		s.unread.mu.Lock()
		defer s.unread.mu.Unlock()
		for _, scan := range s.unread.slots {
			if scan.token == token && scan.query == q && time.Now().Before(scan.expires) {
				return scan, nil
			}
		}
		return unreadScan{}, ErrStreamCursor
	}
	scan := unreadScan{query: q, more: true}
	// Publication dates can be backdated. Both tables use AUTOINCREMENT.
	err := s.db.QueryRow(ctx, `SELECT COALESCE(MAX(id),0), (SELECT COALESCE(MAX(id),0) FROM story_clusters) FROM articles`).Scan(&scan.articles.maxID, &scan.clusters.maxID)
	return scan, err
}

func (s *StreamService) unreadPage(ctx context.Context, q model.StreamQuery, limit int, platform string) (*model.StreamPage, error) {
	var cutoff string
	if q.Sort == "shares" {
		window, err := parseShareWindow(q.Window)
		if err != nil {
			return nil, err
		}
		cutoff = db.FormatTime(time.Now().Add(-window))
	}
	scan, err := s.beginUnread(ctx, q)
	if err != nil {
		return nil, err
	}
	page := &model.StreamPage{Items: make([]model.StreamItem, 0, limit)}
fill:
	for len(scan.pending) != 0 || scan.more {
		var entries []streamEntry
		if len(scan.pending) == 0 {
			entries, err = s.nextUnreadWindow(ctx, &scan, platform, cutoff)
			if err != nil {
				return nil, err
			}
		}
		n := len(scan.pending)
		if entries == nil {
			// Read fresh state in batches. Rows may have been read or deleted
			// on another device. A missing row must not consume a page slot.
			n = min(n, max(limit+1-len(page.Items), streamDefaultLimit))
			keys := scan.pending[:n]
			entries, err = s.unreadEntries(ctx, q, keys, platform, cutoff)
			if err != nil {
				return nil, err
			}
		}
		byKey := make(map[trackedStoryKey]int, len(entries))
		for i, entry := range entries {
			byKey[entryKey(entry)] = i
		}
		for i, key := range scan.pending[:n] {
			index, ok := byKey[key]
			if !ok {
				continue
			}
			if len(page.Items) == limit {
				// Leave this first unseen item for the next page.
				scan.pending = scan.pending[i:]
				page.HasMore = true
				break fill
			}
			page.Items = append(page.Items, entries[index].item)
		}
		scan.pending = scan.pending[n:]
	}
	if err := s.hydratePageMediaAndVoices(ctx, page.Items); err != nil {
		return nil, err
	}
	if page.HasMore {
		page.NextCursor = s.unread.save(scan)
	}
	return page, nil
}

func entryKey(e streamEntry) trackedStoryKey {
	return trackedStoryKey{e.item.Kind, e.item.ID}
}

type unreadRow struct {
	key   trackedStoryKey
	stamp string
}

// Seek before applying the candidate limit. A full window never truncates
// the archive, even if thousands of items have the same publication time.
func (s *StreamService) unreadRows(ctx context.Context, q model.StreamQuery, kind string, source unreadSource, platform, cutoff string) ([]unreadRow, error) {
	b := &statementBuilder{}
	var where []string
	var from, id, stamp string
	direction, op := " ASC", " > "
	if kind == "article" {
		from, id, stamp = "articles a JOIN feeds f ON f.id = a.feed_id", "a.id", "a.published_at"
		where = articleConditions(b, q, platform)
		if q.Sort == "chrono" && q.Scope == "saved" {
			// Match saved_at DESC NULLS LAST, id DESC, including legacy nulls.
			stamp, direction, op = "COALESCE(a.saved_at, '')", " DESC", " < "
		}
		if cutoff != "" {
			where = append(where, sharedArticleCondition(b, cutoff))
		}
	} else {
		from, id, stamp = "story_clusters sc", "sc.id", "sc.last_published_at"
		where = clusterConditions(b, q)
	}
	where = append(where, id+" <= "+b.arg(source.maxID))
	if source.id != 0 {
		where = append(where, fmt.Sprintf("(%s < ? OR (%s = ? AND %s%s?))", stamp, stamp, id, op))
		b.args = append(b.args, source.stamp, source.stamp, source.id)
	}
	sql := "SELECT " + id + ", " + stamp + " FROM " + from + " WHERE " + strings.Join(where, " AND ") +
		" ORDER BY " + stamp + " DESC, " + id + direction + " LIMIT " + b.arg(streamCandidateMinimum+1)
	rows, err := s.db.Query(ctx, sql, b.args...)
	if err != nil {
		return nil, fmt.Errorf("load unread %s keys: %w", kind, err)
	}
	defer rows.Close()
	var batch []unreadRow
	for rows.Next() {
		row := unreadRow{key: trackedStoryKey{kind: kind}}
		if err := rows.Scan(&row.key.id, &row.stamp); err != nil {
			return nil, err
		}
		batch = append(batch, row)
	}
	return batch, rows.Err()
}

// Keep one recency window in a stable order. For mixed chronological streams
// take only the shared prefix, leaving older rows on either side for the next seek.
func (s *StreamService) nextUnreadWindow(ctx context.Context, scan *unreadScan, platform, cutoff string) ([]streamEntry, error) {
	q := scan.query
	articles, err := s.unreadRows(ctx, q, "article", scan.articles, platform, cutoff)
	if err != nil {
		return nil, err
	}
	var clusters []unreadRow
	if q.Scope != "feed" && q.Scope != "saved" {
		clusters, err = s.unreadRows(ctx, q, "cluster", scan.clusters, platform, cutoff)
		if err != nil {
			return nil, err
		}
	}
	scan.more = len(articles) > streamCandidateMinimum || len(clusters) > streamCandidateMinimum
	articles = articles[:min(len(articles), streamCandidateMinimum)]
	clusters = clusters[:min(len(clusters), streamCandidateMinimum)]
	batch := append(articles, clusters...)
	if q.Sort == "chrono" && len(clusters) > 0 {
		// Stable ties keep articles before clusters, then IDs ascending.
		slices.SortStableFunc(batch, func(a, b unreadRow) int { return strings.Compare(b.stamp, a.stamp) })
		if len(batch) > streamCandidateMinimum {
			scan.more = true
			batch = batch[:streamCandidateMinimum]
		}
	}
	keys := make([]trackedStoryKey, 0, len(batch))
	for _, row := range batch {
		source := &scan.articles
		if row.key.kind == "cluster" {
			source = &scan.clusters
		}
		source.stamp, source.id = row.stamp, row.key.id
		keys = append(keys, row.key)
	}
	// Chronological keys are already ordered. Only fetch the visible page.
	if q.Sort == "chrono" {
		scan.pending = keys
		return nil, nil
	}
	entries, err := s.unreadEntries(ctx, q, keys, platform, cutoff)
	if err != nil {
		return nil, err
	}
	if q.Sort == "ranked" {
		sort.Slice(entries, func(i, j int) bool { return rankedLess(entries[i], entries[j]) })
	}
	scan.pending = keys[:0]
	for _, entry := range entries {
		scan.pending = append(scan.pending, entryKey(entry))
	}
	return entries, nil
}

func (s *StreamService) unreadEntries(ctx context.Context, q model.StreamQuery, keys []trackedStoryKey, platform, cutoff string) ([]streamEntry, error) {
	var articles, clusters []int64
	for _, key := range keys {
		if key.kind == "cluster" {
			clusters = append(clusters, key.id)
		} else {
			articles = append(articles, key.id)
		}
	}
	var entries []streamEntry
	if len(articles) > 0 {
		b := &statementBuilder{}
		where := articleConditions(b, q, platform)
		where = append(where, "a.id IN (SELECT value FROM json_each("+b.arg(db.JSONInt64s(articles))+"))")
		items, err := s.scanStreamArticles(ctx, "SELECT "+streamArticleColumns+articleJoins+" WHERE "+strings.Join(where, " AND "), b.args)
		if err != nil {
			return nil, err
		}
		entries = items
	}
	if len(clusters) > 0 {
		b := &statementBuilder{}
		where := clusterConditions(b, q)
		where = append(where, "sc.id IN (SELECT value FROM json_each("+b.arg(db.JSONInt64s(clusters))+"))")
		items, err := s.scanStreamClusters(ctx, b, where)
		if err != nil {
			return nil, err
		}
		entries = append(entries, items...)
	}
	if q.Sort == "shares" {
		return s.mostSharedEntries(ctx, entries, cutoff)
	}
	if err := s.scoreStreamEntries(ctx, entries); err != nil {
		return nil, err
	}
	return entries, nil
}
