package service

import (
	"context"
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
