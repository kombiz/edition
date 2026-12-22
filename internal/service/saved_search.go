package service

import (
	"strings"

	"github.com/obra/edition/internal/db"
)

// savedSearchMaxTerms keeps a pasted page within SQLite's expression limits.
const savedSearchMaxTerms = 100

// savedSearchCondition matches saved articles that contain every search word in
// their title, text, source, author or note.
func savedSearchCondition(builder *statementBuilder, query string) string {
	include, exclude := db.FTSTerms(query)
	if len(include) == 0 {
		return "1 = 0"
	}
	include, exclude = include[:min(len(include), savedSearchMaxTerms)], exclude[:min(len(exclude), savedSearchMaxTerms)]
	inArticle := func(term string) string {
		return "(a.id IN (SELECT rowid FROM articles_fts WHERE articles_fts MATCH " + builder.arg(term) +
			") OR a.id IN (SELECT rowid FROM saved_articles_fts WHERE saved_articles_fts MATCH " + builder.arg(term) + "))"
	}
	conditions := make([]string, 0, len(include)+len(exclude))
	for _, term := range include {
		conditions = append(conditions, inArticle(term))
	}
	for _, term := range exclude {
		conditions = append(conditions, "NOT "+inArticle(term))
	}
	return strings.Join(conditions, " AND ")
}
