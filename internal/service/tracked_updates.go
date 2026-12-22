package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

type trackedStoryKey struct {
	kind string
	id   int64
}

// Identify the first time a post became visible in the story. A second
// attachment for a visible post must not count it as new again.
const trackedUpdatesSQL = `
WITH tracked AS (
	SELECT kind, target_id, COALESCE(updates_seen_at, created_at) AS seen
	FROM tracked_stories
	WHERE (kind = 'cluster' AND target_id IN (SELECT value FROM json_each(?)))
	   OR (kind = 'article' AND target_id IN (SELECT value FROM json_each(?)))
), post_paths AS (
	SELECT t.kind, t.target_id, p.social_post_id AS post_id, p.created_at AS attached
	FROM tracked t JOIN social_post_attachments p ON p.cluster_id = t.target_id
	WHERE t.kind = 'cluster'
	UNION ALL
	SELECT t.kind, t.target_id, p.social_post_id, MAX(m.added_at, p.created_at)
	FROM tracked t JOIN story_cluster_articles m ON m.cluster_id = t.target_id
	JOIN social_post_attachments p ON p.article_id = m.article_id
	WHERE t.kind = 'cluster'
	UNION ALL
	SELECT t.kind, t.target_id, p.social_post_id, p.created_at
	FROM tracked t JOIN social_post_attachments p ON p.article_id = t.target_id
	WHERE t.kind = 'article'
), visible_posts AS (
	SELECT p.kind, p.target_id, p.post_id, MIN(p.attached) AS attached
	FROM post_paths p JOIN social_posts sp ON sp.id = p.post_id
	JOIN social_accounts sa ON sa.id = sp.author_id AND sa.muted = 0
	GROUP BY p.kind, p.target_id, p.post_id
)
SELECT t.kind, t.target_id, 'source', m.article_id, m.added_at
FROM tracked t JOIN story_cluster_articles m ON m.cluster_id = t.target_id
WHERE t.kind = 'cluster' AND m.added_at > t.seen
UNION ALL
SELECT t.kind, t.target_id, 'post', p.post_id, p.attached
FROM tracked t JOIN visible_posts p ON p.kind = t.kind AND p.target_id = t.target_id
WHERE p.attached > t.seen
ORDER BY 1, 2, 3, 4
`

func (s *StreamService) hydrateTrackedUpdates(ctx context.Context, items []model.StreamItem) error {
	index := make(map[trackedStoryKey]int)
	var clusters, articles []int64
	for i, item := range items {
		if !item.IsTracked {
			continue
		}
		index[trackedStoryKey{item.Kind, item.ID}] = i
		if item.Kind == "cluster" {
			clusters = append(clusters, item.ID)
		} else {
			articles = append(articles, item.ID)
		}
	}
	if len(index) == 0 {
		return nil
	}
	rows, err := s.db.Query(ctx, trackedUpdatesSQL, db.JSONInt64s(clusters), db.JSONInt64s(articles))
	if err != nil {
		return fmt.Errorf("load tracked story updates: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key trackedStoryKey
		var updateKind string
		var id int64
		var attached time.Time
		if err := rows.Scan(&key.kind, &key.id, &updateKind, &id, db.ScanTime(&attached)); err != nil {
			return err
		}
		item := &items[index[key]]
		// Count only posts that have a row in this card's Connections tray.
		if updateKind == "post" && (item.Voices == nil || !slices.ContainsFunc(item.Voices.InlineVoices, func(voice model.SocialVoice) bool {
			return voice.PostID == id
		})) {
			continue
		}
		if item.Updates == nil {
			item.Updates = &model.StoryUpdates{}
		}
		if updateKind == "source" {
			item.Updates.ArticleIDs = append(item.Updates.ArticleIDs, id)
		} else {
			item.Updates.PostIDs = append(item.Updates.PostIDs, id)
		}
		if attached.After(item.Updates.Through) {
			item.Updates.Through = attached
		}
	}
	return rows.Err()
}

// MarkUpdatesSeen advances the checkpoint only through the updates the
// reader saw. Old retries cannot move it backward or acknowledge a re-track.
func (s *ArchiveService) MarkUpdatesSeen(ctx context.Context, kind string, id int64, through time.Time) error {
	if (kind != "article" && kind != "cluster") || id <= 0 || through.IsZero() || through.After(time.Now()) {
		return ErrInvalidInput
	}
	checkpoint := db.FormatTime(through)
	result, err := s.db.Exec(ctx, `
		UPDATE tracked_stories SET updates_seen_at = MAX(COALESCE(updates_seen_at, created_at), ?)
		WHERE kind = ? AND target_id = ? AND created_at <= ?`, checkpoint, kind, id, checkpoint)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

// followedUpdatesPage filters before paginating so an older story with a new
// source can appear ahead of a recently published story with no changes.
func (s *StreamService) followedUpdatesPage(ctx context.Context, entries []streamEntry, subjectMatches map[trackedStoryKey][]string, limit, offset int) (*model.StreamPage, error) {
	items := make([]model.StreamItem, len(entries))
	for i, entry := range entries {
		items[i] = entry.item
		items[i].FollowedSubjects = subjectMatches[trackedStoryKey{items[i].Kind, items[i].ID}]
		items[i].IsTracked = len(subjectMatches) == 0
	}
	if len(subjectMatches) > 0 && s.enricher != nil {
		if err := s.enricher.Enrich(ctx, items); err != nil {
			return nil, err
		}
	}
	if s.social != nil {
		if err := s.social.LoadVoicesForStreamItems(ctx, items); err != nil {
			return nil, err
		}
	}
	if err := s.hydrateTrackedUpdates(ctx, items); err != nil {
		return nil, err
	}
	items = slices.DeleteFunc(items, func(item model.StreamItem) bool { return item.Updates == nil && len(item.FollowedSubjects) == 0 })
	slices.SortFunc(items, func(a, b model.StreamItem) int {
		if order := followedItemTime(b).Compare(followedItemTime(a)); order != 0 {
			return order
		}
		if order := cmp.Compare(a.Kind, b.Kind); order != 0 {
			return order
		}
		return cmp.Compare(a.ID, b.ID)
	})
	start := min(offset, len(items))
	end := min(start+limit, len(items))
	page := &model.StreamPage{Items: items[start:end], HasMore: end < len(items)}
	if page.HasMore {
		page.NextCursor = encodeStreamCursor(end)
	}
	if err := s.hydrateLeadImages(ctx, page.Items); err != nil {
		return nil, err
	}
	if s.features.AIHeadlines || s.features.AITags {
		if err := s.hydrateStoryEnrichment(ctx, page.Items); err != nil {
			return nil, err
		}
	}
	return page, nil
}
