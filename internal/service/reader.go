package service

import (
	"context"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

// ReaderQuery lists individual posts, including every member of a story.
// The cursor is the last article ID returned, independent of mutable titles,
// publication times, and state changes on other devices.
type ReaderQuery struct {
	FeedID       int64
	Unread       bool
	Saved        bool
	FetchedSince string
	BeforeID     int64
	Limit        int
}

const readerSubscription = "f.kind NOT IN ('manual', 'social') AND f.unsubscribed_at IS NULL"

func (s *StreamService) ReaderIDs(ctx context.Context, q ReaderQuery) ([]int64, bool, error) {
	query := "SELECT a.id FROM articles a JOIN feeds f ON f.id = a.feed_id WHERE "
	var args []any
	if q.Saved {
		// Include the entire Edition Saved list, even standalone bookmarks.
		query += "a.is_saved"
	} else {
		query += readerSubscription
	}
	if q.FeedID != 0 {
		query += " AND a.feed_id = ?"
		args = append(args, q.FeedID)
	}
	if q.Unread {
		query += " AND NOT a.is_read"
	}
	if q.FetchedSince != "" {
		query += " AND a.fetched_at >= ?"
		args = append(args, q.FetchedSince)
	}
	if q.BeforeID != 0 {
		query += " AND a.id < ?"
		args = append(args, q.BeforeID)
	}
	rows, err := s.db.Query(ctx, query+" ORDER BY a.id DESC LIMIT ?", append(args, q.Limit+1)...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	ids := make([]int64, 0, q.Limit)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, false, err
		}
		if len(ids) == q.Limit {
			return ids, true, nil
		}
		ids = append(ids, id)
	}
	return ids, false, rows.Err()
}

// ReaderArticles fetches a single Reader client batch. A post pruned between
// listing and download simply falls out of the response.
func (s *StreamService) ReaderArticles(ctx context.Context, ids []int64) ([]model.Article, error) {
	rows, err := s.db.Query(ctx, articleSelectSQL+`
        JOIN json_each(?) batch ON a.id=batch.value
        WHERE a.is_saved OR (`+readerSubscription+`)
        ORDER BY batch.key`, db.JSONInt64s(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []model.Article
	for rows.Next() {
		a, err := scanArticle(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, a)
	}
	return items, rows.Err()
}

// SetReaderState applies a single Reader tag operation. Scope the write in
// the statement itself. A stale tag on a pruned or unsubscribed post is
// harmless, and an unstar can never invoke manual bookmark deletion.
func (s *MutationService) SetReaderState(ctx context.Context, ids []int64, state string, value bool) error {
	var fields string
	switch state {
	case "read":
		fields = "is_read = ?, read_at = ?"
		// Clients send "mark all read" as a list of posts. Only a single post
		// counts as read by the reader, as in SetArticlesReadBulk.
		if !value {
			fields += ", read_story = 0"
		} else if len(ids) == 1 {
			fields += ", read_story = 1"
		}
	case "saved":
		fields = "is_saved = ?, saved_at = ?"
	default:
		return ErrInvalidInput
	}
	now := db.Now()
	var at any
	if value {
		at = now
	}
	_, err := s.db.Exec(ctx, `UPDATE articles SET `+fields+`, state_updated_at = ?
        WHERE id IN (SELECT value FROM json_each(?))
          AND feed_id IN (SELECT f.id FROM feeds f WHERE `+readerSubscription+`)`,
		value, at, now, db.JSONInt64s(ids))
	return err
}
