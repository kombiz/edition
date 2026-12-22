package service

import (
	"context"
	"fmt"
	"slices"

	"github.com/obra/edition/internal/config"
	"github.com/obra/edition/internal/db"
)

// PersonalTag is one of the reader's tags and how many stories have it.
type PersonalTag struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// PersonalTagList holds the reader's tags, and known tags to suggest.
type PersonalTagList struct {
	Mine        []PersonalTag `json:"mine"`
	Suggestions []string      `json:"suggestions"`
}

// shownTagSQL applies the reader's tag renames when tag rules are on.
func shownTagSQL(features config.Features, term string) string {
	if features.TagTaxonomy {
		return canonicalTagSQL(term)
	}
	return term
}

// SetPersonalTag adds or removes the reader's tag on a story and returns the
// story's tags. On a grouped story it applies to every article in the group.
func (s *StreamService) SetPersonalTag(ctx context.Context, kind string, id int64, tag string, on bool) ([]string, error) {
	slug := normalizeTagSlug(tag)
	members := map[string]string{
		"article": `SELECT id AS article_id FROM articles WHERE id = ?`,
		"cluster": `SELECT article_id FROM story_cluster_articles WHERE cluster_id = ?`,
	}[kind]
	if slug == "" || members == "" || id <= 0 {
		return nil, ErrInvalidInput
	}
	var exists bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (`+members+`)`, id).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrNotFound
	}
	requested := `(SELECT ` + shownTagSQL(s.features, "input.slug") + ` FROM (SELECT ? AS slug) input)`
	var err error
	if on {
		_, err = s.db.Exec(ctx, `INSERT INTO personal_tags (article_id, tag, created_at)
			SELECT article_id, `+requested+`, ? FROM (`+members+`) WHERE true
			ON CONFLICT DO NOTHING`, slug, db.Now(), id)
	} else {
		_, err = s.db.Exec(ctx, `DELETE FROM personal_tags WHERE article_id IN (`+members+`)
			AND `+shownTagSQL(s.features, "personal_tags.tag")+` = `+requested, id, slug)
	}
	if err != nil {
		return nil, fmt.Errorf("set tag on %s:%d: %w", kind, id, err)
	}
	tags, err := loadPersonalTags(ctx, s.db, s.features, kind, []int64{id})
	if err != nil {
		return nil, err
	}
	return append([]string{}, tags[id]...), nil
}

// ListPersonalTags returns the reader's tags by name.
func (s *StreamService) ListPersonalTags(ctx context.Context) (PersonalTagList, error) {
	list := PersonalTagList{Mine: []PersonalTag{}}
	mine, err := queryAll(ctx, s.db, `SELECT `+shownTagSQL(s.features, "p.tag")+` AS shown,
			COUNT(DISTINCT COALESCE('cluster:' || m.cluster_id, 'article:' || p.article_id))
		FROM personal_tags p LEFT JOIN story_cluster_articles m ON m.article_id = p.article_id
		GROUP BY shown ORDER BY shown`, func(row rowScanner) (PersonalTag, error) {
		var tag PersonalTag
		err := row.Scan(&tag.Tag, &tag.Count)
		return tag, err
	})
	if err != nil {
		return list, err
	}
	list.Mine = append(list.Mine, mine...)
	list.Suggestions, err = knownTags(ctx, s.db, s.features.TagTaxonomy)
	return list, err
}

func loadPersonalTags(ctx context.Context, d *db.DB, features config.Features, kind string, ids []int64) (map[int64][]string, error) {
	tags := make(map[int64][]string)
	if len(ids) == 0 || !features.AITags {
		return tags, nil
	}
	source := `SELECT article_id AS target_id, tag FROM personal_tags WHERE article_id IN (SELECT value FROM json_each(?))`
	if kind == "cluster" {
		source = `SELECT m.cluster_id AS target_id, p.tag FROM story_cluster_articles m
			JOIN personal_tags p ON p.article_id = m.article_id WHERE m.cluster_id IN (SELECT value FROM json_each(?))`
	}
	rows, err := d.Query(ctx, `SELECT DISTINCT target_id, `+shownTagSQL(features, "mine.tag")+` AS shown
		FROM (`+source+`) mine ORDER BY target_id, shown`, db.JSONInt64s(ids))
	if err != nil {
		return nil, fmt.Errorf("load personal tags: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var tag string
		if err := rows.Scan(&id, &tag); err != nil {
			return nil, err
		}
		tags[id] = append(tags[id], tag)
	}
	return tags, rows.Err()
}

// withoutTags drops the AI tags the reader already added.
func withoutTags(tags, drop []string) []string {
	if len(drop) == 0 {
		return tags
	}
	return slices.DeleteFunc(slices.Clone(tags), func(tag string) bool { return slices.Contains(drop, tag) })
}
