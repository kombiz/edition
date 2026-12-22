package service

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

type SubjectFollows struct {
	Topics []int64  `json:"topics"`
	Tags   []string `json:"tags"`
}

func (s *StreamService) ListSubjectFollows(ctx context.Context) (SubjectFollows, error) {
	follows := SubjectFollows{Topics: []int64{}, Tags: []string{}}
	query := `SELECT topic_id, tag FROM subject_follows ORDER BY topic_id, tag`
	if s.features.TagTaxonomy {
		query = `SELECT DISTINCT topic_id, ` + canonicalTagSQL("sf.tag") + ` AS tag
			FROM subject_follows sf ORDER BY 1, 2`
	}
	rows, err := s.db.Query(ctx, query)
	if err != nil {
		return follows, err
	}
	defer rows.Close()
	for rows.Next() {
		var topicID *int64
		var tag *string
		if err := rows.Scan(&topicID, &tag); err != nil {
			return follows, err
		}
		if topicID != nil {
			follows.Topics = append(follows.Topics, *topicID)
		} else if s.features.AITags {
			follows.Tags = append(follows.Tags, *tag)
		}
	}
	return follows, rows.Err()
}

func (s *StreamService) SetSubjectFollow(ctx context.Context, kind, key string, follow bool) error {
	switch kind {
	case "topic":
		id, err := strconv.ParseInt(key, 10, 64)
		if err != nil || id <= 0 {
			return ErrInvalidInput
		}
		if !follow {
			_, err = s.db.Exec(ctx, `DELETE FROM subject_follows WHERE topic_id = ?`, id)
			return err
		}
		var found int64
		err = s.db.WriteQueryRow(ctx, `
			INSERT INTO subject_follows (topic_id, followed_at)
			SELECT id, ? FROM topics WHERE id = ?
			ON CONFLICT (topic_id) DO UPDATE SET followed_at = followed_at
			RETURNING topic_id`, db.Now(), id).Scan(&found)
		if errors.Is(err, db.ErrNoRows) {
			return ErrNotFound
		}
		return err
	case "tag":
		tags := normalizeAITags([]string{key})
		if !s.features.AITags || len(tags) != 1 || tags[0] != key {
			return ErrInvalidInput
		}
		if s.features.TagTaxonomy {
			return s.setCanonicalTagFollow(ctx, key, follow)
		}
		if !follow {
			_, err := s.db.Exec(ctx, `DELETE FROM subject_follows WHERE tag = ?`, key)
			return err
		}
		_, err := s.db.Exec(ctx, `INSERT INTO subject_follows (tag, followed_at) VALUES (?, ?) ON CONFLICT (tag) DO NOTHING`, key, db.Now())
		return err
	default:
		return ErrInvalidInput
	}
}

// Match stories at their current cluster identity, so a member article
// never creates a second row for the same story.
const followedSubjectRecentStartSQL = `
WITH recent AS (
	SELECT 'cluster' AS kind, sc.id, sc.last_published_at AS published
	FROM story_clusters sc
	WHERE sc.last_published_at >= ?`
const followedSubjectRecentArticlesSQL = `
	UNION ALL
	SELECT 'article', a.id, a.published_at
	FROM articles a JOIN feeds f ON f.id = a.feed_id
	WHERE a.published_at >= ? AND f.kind <> 'manual'
	  AND NOT EXISTS (SELECT 1 FROM story_cluster_articles m WHERE m.article_id = a.id)`
const followedSubjectUnreadSQL = followedSubjectRecentStartSQL + " AND " + clusterHasUnreadMemberSQL +
	followedSubjectRecentArticlesSQL + " AND a.is_read = false) "
const followedSubjectAllSQL = followedSubjectRecentStartSQL + followedSubjectRecentArticlesSQL + ") "

// include_history adds the full week for the briefing while Updates you
// follow continues to respect the time each follow started.
const followedSubjectWindowSQL = `, follow_window(include_history) AS (VALUES (?))`

const followedSubjectMatchesSQL = followedSubjectWindowSQL + `, topic_matches AS (
	SELECT r.kind, r.id, t.name AS label
	FROM subject_follows sf JOIN topics t ON t.id = sf.topic_id
	JOIN article_topics at ON at.topic_id = t.id
	LEFT JOIN story_cluster_articles m ON m.article_id = at.article_id
	JOIN recent r ON r.kind = CASE WHEN m.cluster_id IS NULL THEN 'article' ELSE 'cluster' END
		AND r.id = COALESCE(m.cluster_id, at.article_id)
		AND ((SELECT include_history FROM follow_window) OR r.published > sf.followed_at)
)
SELECT kind, id, label FROM topic_matches
UNION
SELECT r.kind, r.id, sf.tag
FROM recent r
JOIN story_ai_enrichment e ON e.kind = r.kind AND e.target_id = r.id
JOIN json_each(e.ai_tags_json) tag
JOIN subject_follows sf ON sf.tag = tag.value
	AND ((SELECT include_history FROM follow_window) OR r.published > sf.followed_at)
WHERE ?
ORDER BY 1, 2, 3
`

func (s *StreamService) followedSubjectMatches(ctx context.Context) (map[trackedStoryKey][]string, error) {
	var hasFollows bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM subject_follows WHERE topic_id IS NOT NULL OR ?)`, s.features.AITags).Scan(&hasFollows); err != nil || !hasFollows {
		return nil, err
	}
	cutoff := db.FormatTime(time.Now().Add(-7 * 24 * time.Hour))
	query := followedSubjectMatchesSQL
	if s.features.TagTaxonomy {
		query = followedSubjectTaxonomySQL
	}
	rows, err := s.db.Query(ctx, followedSubjectUnreadSQL+query, cutoff, cutoff, false, s.features.AITags)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	matches := make(map[trackedStoryKey][]string)
	for rows.Next() {
		var key trackedStoryKey
		var label string
		if err := rows.Scan(&key.kind, &key.id, &label); err != nil {
			return nil, err
		}
		matches[key] = append(matches[key], label)
	}
	return matches, rows.Err()
}

func subjectMatchIDs(matches map[trackedStoryKey][]string, kind string) []int64 {
	var ids []int64
	for key := range matches {
		if key.kind == kind {
			ids = append(ids, key.id)
		}
	}
	return ids
}

func followedItemTime(item model.StreamItem) time.Time {
	if item.Updates != nil {
		if len(item.FollowedSubjects) == 0 || item.Updates.Through.After(item.PublishedAt) {
			return item.Updates.Through
		}
	}
	return item.PublishedAt
}

func trackedOrFollowedSubject(builder *statementBuilder, kind, id string, subjectIDs []int64) string {
	tracked := `EXISTS (SELECT 1 FROM tracked_stories t WHERE t.kind = '` + kind + `' AND t.target_id = ` + id + `)`
	if len(subjectIDs) == 0 {
		return tracked
	}
	return "(" + tracked + " OR " + id + " IN (SELECT value FROM json_each(" + builder.arg(db.JSONInt64s(subjectIDs)) + ")))"
}
