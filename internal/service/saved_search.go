package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

// savedSearchMaxTerms keeps a pasted page within SQLite's expression limits.
const savedSearchMaxTerms = 100

// savedStoryCommentsSQL joins article a to every unmuted comment on its story:
// on the article, on another source in the same story, or on the story itself.
const savedStoryCommentsSQL = `social_post_attachments spa
	JOIN social_posts sp ON sp.id = spa.social_post_id
	JOIN social_accounts sa ON sa.id = sp.author_id AND sa.muted = 0
	WHERE (spa.article_id = a.id
		OR spa.article_id IN (SELECT other.article_id FROM story_cluster_articles own
			JOIN story_cluster_articles other ON other.cluster_id = own.cluster_id WHERE own.article_id = a.id)
		OR spa.cluster_id IN (SELECT cluster_id FROM story_cluster_articles WHERE article_id = a.id))`

// savedSearch holds one search of Saved. An article matches when it contains
// every word in its title, text, source, author or note. A single comment on
// its story may supply the words the article lacks.
type savedSearch struct{ include, exclude []string }

func newSavedSearch(query string) savedSearch {
	include, exclude := db.FTSTerms(query)
	return savedSearch{include[:min(len(include), savedSearchMaxTerms)], exclude[:min(len(exclude), savedSearchMaxTerms)]}
}

// where requires every included word and no excluded one, using match to test a
// single word.
func (s savedSearch) where(match func(term string) string) string {
	conditions := make([]string, 0, len(s.include)+len(s.exclude))
	for _, term := range s.include {
		conditions = append(conditions, match(term))
	}
	for _, term := range s.exclude {
		conditions = append(conditions, "NOT "+match(term))
	}
	return strings.Join(conditions, " AND ")
}

func (s savedSearch) inArticle(b *statementBuilder) string {
	return s.where(func(term string) string { return "(" + articleHasTerm(b, term) + ")" })
}

func (s savedSearch) inArticleAndComment(b *statementBuilder) string {
	return s.where(func(term string) string {
		return "(" + articleHasTerm(b, term) +
			" OR sp.id IN (SELECT rowid FROM social_posts_fts WHERE social_posts_fts MATCH " + b.arg(term) + "))"
	})
}

func articleHasTerm(b *statementBuilder, term string) string {
	return "a.id IN (SELECT rowid FROM articles_fts WHERE articles_fts MATCH " + b.arg(term) +
		") OR a.id IN (SELECT rowid FROM saved_articles_fts WHERE saved_articles_fts MATCH " + b.arg(term) + ")"
}

// savedSearchCondition matches the saved articles a search finds.
func savedSearchCondition(b *statementBuilder, query string) string {
	search := newSavedSearch(query)
	if len(search.include) == 0 {
		return "1 = 0"
	}
	return "((" + search.inArticle(b) + ") OR EXISTS (SELECT 1 FROM " + savedStoryCommentsSQL +
		" AND " + search.inArticleAndComment(b) + "))"
}

// attachCommentMatches shows the comment behind each result that the article
// alone does not explain. Followed people come first, then the most shared.
func (s *StreamService) attachCommentMatches(ctx context.Context, items []model.StreamItem, query string) error {
	search := newSavedSearch(query)
	if len(items) == 0 || len(search.include) == 0 {
		return nil
	}
	byID := make(map[int64]*model.StreamItem, len(items))
	ids := make([]int64, 0, len(items))
	for i := range items {
		byID[items[i].ID] = &items[i]
		ids = append(ids, items[i].ID)
	}
	b := &statementBuilder{}
	// The snippet needs a MATCH of its own, on any of the words.
	rows, err := s.db.Query(ctx, `WITH found AS (
			SELECT DISTINCT a.id AS article_id, sp.id AS post_id, sa.handle, sp.post_url,
				sa.is_followed, sp.like_count + sp.repost_count * 2 AS shared
			FROM articles a JOIN `+savedStoryCommentsSQL+`
				AND a.id IN (SELECT value FROM json_each(`+b.arg(db.JSONInt64s(ids))+`))
				AND NOT (`+search.inArticle(b)+`)
				AND `+search.inArticleAndComment(b)+`
		), best AS (
			SELECT *, row_number() OVER (PARTITION BY article_id ORDER BY is_followed DESC, shared DESC, post_id DESC) AS place FROM found
		)
		SELECT best.article_id, best.handle, best.post_url, snippet(social_posts_fts, -1, '', '', '…', 24)
		FROM best CROSS JOIN social_posts_fts ON social_posts_fts.rowid = best.post_id
		WHERE best.place = 1 AND social_posts_fts MATCH `+b.arg(strings.Join(search.include, " OR ")), b.args...)
	if err != nil {
		return fmt.Errorf("explain saved search: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var match model.CommentMatch
		if err := rows.Scan(&id, &match.Author, &match.URL, &match.Snippet); err != nil {
			return err
		}
		byID[id].Match = &match
	}
	return rows.Err()
}
