package service

import (
	"context"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

// Match one exact JSON array element before applying an offset or limit.
func storyTagPredicate(kind, id, tag string, taxonomy bool) string {
	if taxonomy {
		return taxonomyStoryTagPredicate(kind, id, tag)
	}
	return `EXISTS (SELECT 1 FROM story_tags t
		WHERE t.kind = '` + kind + `' AND t.target_id = ` + id + ` AND t.tag = ` + tag + `)`
}

func (s *StreamService) hydrateStoryEnrichment(ctx context.Context, items []model.StreamItem) error {
	if len(items) == 0 {
		return nil
	}
	var clusters, articles []int64
	for _, item := range items {
		if item.Kind == "cluster" {
			clusters = append(clusters, item.ID)
		} else {
			articles = append(articles, item.ID)
		}
	}
	var aliases map[string]string
	if s.features.TagTaxonomy {
		var err error
		aliases, err = loadTagAliases(ctx, s.db)
		if err != nil {
			return err
		}
	}
	rows, err := s.db.Query(ctx, `
		SELECT kind, target_id, ai_headline, ai_tags_json FROM story_ai_enrichment
		WHERE (kind = 'cluster' AND target_id IN (SELECT value FROM json_each(?)))
		   OR (kind = 'article' AND target_id IN (SELECT value FROM json_each(?)))`,
		db.JSONInt64s(clusters), db.JSONInt64s(articles))
	if err != nil {
		return err
	}
	defer rows.Close()
	type key struct {
		kind string
		id   int64
	}
	index := make(map[key]*model.StreamItem, len(items))
	for i := range items {
		index[key{items[i].Kind, items[i].ID}] = &items[i]
	}
	for rows.Next() {
		var k key
		var headline, tags string
		if err := rows.Scan(&k.kind, &k.id, &headline, &tags); err != nil {
			return err
		}
		item := index[k]
		item.AIHeadline, item.AITags, err = visibleStoryEnrichment(s.features, headline, tags)
		item.AITags = canonicalTags(item.AITags, aliases)
		if err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for kind, ids := range map[string][]int64{"cluster": clusters, "article": articles} {
		mine, err := loadPersonalTags(ctx, s.db, s.features, kind, ids)
		if err != nil {
			return err
		}
		for id, tags := range mine {
			item := index[key{kind, id}]
			item.MyTags, item.AITags = tags, withoutTags(item.AITags, tags)
		}
	}
	return nil
}
