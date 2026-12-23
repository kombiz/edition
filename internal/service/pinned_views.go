package service

import (
	"context"
	"fmt"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

// PinnedView is one saved way to look at a subject. Title names the topic or
// feed, and is empty for a view of one tag.
type PinnedView struct {
	ID      int64  `json:"id"`
	Scope   string `json:"scope"`
	ScopeID int64  `json:"scope_id,omitempty"`
	Title   string `json:"title,omitempty"`
	Tag     string `json:"tag,omitempty"`
	Filter  string `json:"filter"`
	Sort    string `json:"sort"`
}

// ListPinnedViews returns the reader's pins, oldest first. Views that need a
// tag are left out while tags are off, and come back with them.
func (s *StreamService) ListPinnedViews(ctx context.Context) ([]PinnedView, error) {
	tag := "v.tag"
	if s.features.TagTaxonomy {
		tag = canonicalTagSQL("v.tag")
	}
	views, err := queryAll(ctx, s.db, `
		SELECT v.id, v.scope, COALESCE(v.topic_id, v.feed_id, 0), COALESCE(t.name, f.title, ''), `+tag+`, v.filter, v.sort
		FROM pinned_views v
		LEFT JOIN topics t ON t.id = v.topic_id
		LEFT JOIN feeds f ON f.id = v.feed_id
		WHERE (v.tag = '' OR ?) AND f.unsubscribed_at IS NULL
		ORDER BY v.id`, func(row rowScanner) (PinnedView, error) {
		var v PinnedView
		err := row.Scan(&v.ID, &v.Scope, &v.ScopeID, &v.Title, &v.Tag, &v.Filter, &v.Sort)
		return v, err
	}, s.features.AITags)
	if err != nil {
		return nil, fmt.Errorf("list pinned views: %w", err)
	}
	return views, nil
}

// PinView saves a view and returns every pin. Pinning the same view again
// changes nothing, also when its tag was renamed in between.
func (s *StreamService) PinView(ctx context.Context, v PinnedView) ([]PinnedView, error) {
	if v.Tag != "" {
		tags := normalizeAITags([]string{v.Tag})
		if !s.features.AITags || len(tags) != 1 || tags[0] != v.Tag {
			return nil, ErrInvalidInput
		}
	}
	if (v.Filter != "unread" && v.Filter != "all") || (v.Sort != "ranked" && v.Sort != "chrono") {
		return nil, ErrInvalidInput
	}
	var topicID, feedID *int64
	switch v.Scope {
	case "topic":
		topicID = &v.ScopeID
	case "feed":
		feedID = &v.ScopeID
	case "all", "saved":
		if v.Tag == "" || v.ScopeID != 0 {
			return nil, ErrInvalidInput
		}
	default:
		return nil, ErrInvalidInput
	}
	if topicID != nil || feedID != nil {
		if v.ScopeID <= 0 {
			return nil, ErrInvalidInput
		}
		// Only what the sidebar lists: active topics, and feeds the reader has.
		var found bool
		if err := s.db.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM topics WHERE id = ? AND status = 'active')
				OR EXISTS (SELECT 1 FROM feeds WHERE id = ? AND unsubscribed_at IS NULL
					AND (kind NOT IN ('manual', 'social') OR (kind = 'social' AND url LIKE 'edition://social-links/%')))`,
			topicID, feedID).Scan(&found); err != nil {
			return nil, fmt.Errorf("find %s %d: %w", v.Scope, v.ScopeID, err)
		}
		if !found {
			return nil, ErrNotFound
		}
	}
	current := func(term string) string {
		if s.features.TagTaxonomy {
			return canonicalTagSQL(term)
		}
		return term
	}
	if _, err := s.db.Exec(ctx, `
		INSERT INTO pinned_views (scope, topic_id, feed_id, tag, filter, sort, pinned_at)
		SELECT n.scope, n.topic_id, n.feed_id, `+current("n.tag")+`, n.filter, n.sort, ?
		FROM (SELECT ? AS scope, ? AS topic_id, ? AS feed_id, ? AS tag, ? AS filter, ? AS sort) n
		WHERE NOT EXISTS (SELECT 1 FROM pinned_views v
			WHERE v.scope = n.scope AND v.topic_id IS n.topic_id AND v.feed_id IS n.feed_id
				AND `+current("v.tag")+` = `+current("n.tag")+` AND v.filter = n.filter AND v.sort = n.sort)
		ON CONFLICT DO NOTHING`,
		db.Now(), v.Scope, topicID, feedID, v.Tag, v.Filter, v.Sort); err != nil {
		return nil, fmt.Errorf("pin view: %w", err)
	}
	return s.ListPinnedViews(ctx)
}

// UnpinView removes one pin. The stories and the subject stay.
func (s *StreamService) UnpinView(ctx context.Context, id int64) ([]PinnedView, error) {
	if _, err := s.db.Exec(ctx, `DELETE FROM pinned_views WHERE id = ?`, id); err != nil {
		return nil, fmt.Errorf("unpin view %d: %w", id, err)
	}
	return s.ListPinnedViews(ctx)
}

// attachTagMatches says why each story is in a list filtered by tag: the
// reader's own tag, the AI's tag, or the story's topic. With tag rules on, a
// narrower tag or an old name can be the reason.
func (s *StreamService) attachTagMatches(ctx context.Context, items []model.StreamItem, tag string) error {
	if len(items) == 0 {
		return nil
	}
	accepted := map[string]bool{tag: true}
	if s.features.TagTaxonomy {
		slugs, err := queryAll(ctx, s.db, `
			WITH requested AS (SELECT `+canonicalTagSQL("input.slug")+` AS slug FROM (SELECT ? AS slug) input)
			SELECT slug FROM requested
			UNION SELECT a.slug FROM tag_ancestry a JOIN requested ON a.ancestor = requested.slug`,
			func(row rowScanner) (string, error) {
				var slug string
				err := row.Scan(&slug)
				return slug, err
			}, tag)
		if err != nil {
			return fmt.Errorf("explain tag %q: %w", tag, err)
		}
		for _, slug := range slugs {
			accepted[slug] = true
		}
	}
	first := func(tags []string) string {
		for _, t := range tags {
			if accepted[t] {
				return t
			}
		}
		return ""
	}
	for i := range items {
		item := &items[i]
		if name := first(item.MyTags); name != "" {
			item.TagMatch = &model.TagMatch{Kind: "mine", Name: name}
		} else if name := first(item.AITags); name != "" {
			item.TagMatch = &model.TagMatch{Kind: "ai", Name: name}
		} else if s.features.TagTaxonomy {
			for _, topic := range item.Topics {
				if accepted[topic.Slug] {
					item.TagMatch = &model.TagMatch{Kind: "topic", Name: topic.Name}
					break
				}
			}
		}
	}
	return nil
}
