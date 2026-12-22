package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/obra/edition/internal/db"
)

const tagReviewKey = "tag_taxonomy_reviewed_at"

type TagRule struct {
	Slug       string `json:"slug"`
	AliasOf    string `json:"alias_of,omitempty"`
	ParentSlug string `json:"parent_slug,omitempty"`
}

type TagReview struct {
	Candidates []string   `json:"candidates"`
	Rules      []TagRule  `json:"rules"`
	LastReview *time.Time `json:"last_review,omitempty"`
	Due        bool       `json:"due"`
}

func (s *StreamService) GetTagReview(ctx context.Context) (TagReview, error) {
	review := TagReview{Candidates: []string{}, Rules: []TagRule{}}
	var reviewedAt time.Time
	err := s.db.QueryRow(ctx, `SELECT value FROM app_settings WHERE key = ?`, tagReviewKey).Scan(db.ScanTime(&reviewedAt))
	if err != nil && !errors.Is(err, db.ErrNoRows) {
		return review, err
	}
	if !reviewedAt.IsZero() {
		review.LastReview = &reviewedAt
	}
	review.Due = reviewedAt.IsZero() || !time.Now().Before(reviewedAt.Add(7*24*time.Hour))

	review.Rules, err = queryAll(ctx, s.db, `SELECT slug, COALESCE(alias_of, ''), COALESCE(parent_slug, '') FROM tag_rules ORDER BY slug`,
		func(row rowScanner) (TagRule, error) {
			var rule TagRule
			err := row.Scan(&rule.Slug, &rule.AliasOf, &rule.ParentSlug)
			return rule, err
		})
	if err != nil {
		return review, err
	}
	review.Candidates, err = queryAll(ctx, s.db, `
		WITH recent AS (
			SELECT ai_tags_json FROM story_ai_enrichment ORDER BY rowid DESC LIMIT 600
		), terms AS (
			SELECT tag.value AS slug FROM recent JOIN json_each(recent.ai_tags_json) tag
			UNION ALL
			SELECT tag FROM personal_tags
			UNION ALL
			SELECT slug FROM topics WHERE status = 'active'
		)
		SELECT terms.slug FROM terms LEFT JOIN tag_rules r ON r.slug = terms.slug
		WHERE r.slug IS NULL GROUP BY terms.slug ORDER BY COUNT(*) DESC, terms.slug LIMIT 50`,
		func(row rowScanner) (string, error) {
			var slug string
			err := row.Scan(&slug)
			return slug, err
		})
	return review, err
}

func (s *StreamService) FinishTagReview(ctx context.Context) error {
	now := db.Now()
	_, err := s.db.Exec(ctx, `INSERT INTO app_settings (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		tagReviewKey, now, now)
	return err
}

func normalizeTagSlug(value string) string {
	if tags := normalizeAITags([]string{value}); len(tags) == 1 {
		return tags[0]
	}
	return ""
}

func (s *StreamService) SaveTagRule(ctx context.Context, rule TagRule) error {
	slug := normalizeTagSlug(rule.Slug)
	if slug == "" || (rule.AliasOf != "" && rule.ParentSlug != "") {
		return ErrInvalidInput
	}
	rawTarget := rule.AliasOf
	if rawTarget == "" {
		rawTarget = rule.ParentSlug
	}
	target := normalizeTagSlug(rawTarget)
	if rawTarget != "" && (target == "" || target == slug) {
		return ErrInvalidInput
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if target != "" {
		var cycle bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tag_ancestry WHERE slug = ? AND ancestor = ?)`,
			target, slug).Scan(&cycle); err != nil {
			return err
		}
		if cycle {
			return ErrConflict
		}
	}
	var alias, parent string
	if rule.AliasOf != "" {
		alias = target
	} else {
		parent = target
	}
	if _, err := tx.Exec(ctx, `INSERT INTO tag_rules (slug, alias_of, parent_slug) VALUES (?, NULLIF(?, ''), NULLIF(?, ''))
		ON CONFLICT (slug) DO UPDATE SET alias_of = excluded.alias_of, parent_slug = excluded.parent_slug`, slug, alias, parent); err != nil {
		return err
	}
	return tx.Commit()
}

func loadTagAliases(ctx context.Context, d *db.DB) (map[string]string, error) {
	rows, err := d.Query(ctx, `SELECT slug, canonical FROM tag_aliases`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	aliases := make(map[string]string)
	for rows.Next() {
		var slug, canonical string
		if err := rows.Scan(&slug, &canonical); err != nil {
			return nil, err
		}
		aliases[slug] = canonical
	}
	return aliases, rows.Err()
}

func canonicalTags(tags []string, aliases map[string]string) []string {
	if len(aliases) == 0 || len(tags) == 0 {
		return tags
	}
	result := make([]string, 0, len(tags))
	for _, tag := range tags {
		if canonical := aliases[tag]; canonical != "" {
			tag = canonical
		}
		if !slices.Contains(result, tag) {
			result = append(result, tag)
		}
	}
	return result
}

// knownTags lists the reader's own tags, then the most used ones. With tag
// rules on, it includes their tags and uses the current name of a renamed one.
func knownTags(ctx context.Context, d *db.DB, rules bool) ([]string, error) {
	return queryAll(ctx, d, `
		WITH recent AS (SELECT ai_tags_json FROM story_ai_enrichment ORDER BY rowid DESC LIMIT 200)
		SELECT CASE WHEN ? THEN COALESCE(a.canonical, terms.slug) ELSE terms.slug END AS slug FROM (
			SELECT tag.value AS slug, 0 AS mine FROM recent JOIN json_each(recent.ai_tags_json) tag
			UNION ALL SELECT tag, 1 FROM personal_tags
			UNION ALL SELECT slug, 0 FROM topics WHERE status = 'active'
			UNION ALL SELECT slug, 0 FROM tag_rules WHERE alias_of IS NULL AND ?
		) terms LEFT JOIN tag_aliases a ON a.slug = terms.slug
		GROUP BY 1 ORDER BY MAX(terms.mine) DESC, COUNT(*) DESC, 1 LIMIT 120`, func(row rowScanner) (string, error) {
		var slug string
		err := row.Scan(&slug)
		return slug, err
	}, rules, rules)
}

// Keep the prompt vocabulary bounded and choose terms from story evidence.
func knownTagHint(ctx context.Context, d *db.DB, input string) (string, error) {
	recent, err := knownTags(ctx, d, true)
	if err != nil {
		return "", err
	}
	lower := strings.ToLower(input)
	var relevant []string
	for _, tag := range recent {
		if strings.Contains(lower, strings.ReplaceAll(tag, "-", " ")) || strings.Contains(lower, tag) {
			relevant = append(relevant, tag)
			if len(relevant) == 20 {
				break
			}
		}
	}
	return strings.Join(relevant, ", "), nil
}

// SQL fragments accept internal column expressions, never user input.
func canonicalTagSQL(term string) string {
	return "COALESCE((SELECT canonical FROM tag_aliases WHERE slug = " + term + "), " + term + ")"
}

func tagTaxonomyMatchSQL(term, requested string) string {
	canonical := canonicalTagSQL(requested)
	return "(" + term + " = " + canonical + " OR EXISTS (SELECT 1 FROM tag_ancestry ancestry WHERE ancestry.slug = " +
		term + " AND ancestry.ancestor = " + canonical + "))"
}

func taxonomyStoryTagPredicate(kind, id, tag string) string {
	topicSource := "FROM article_topics at JOIN topics t ON t.id = at.topic_id WHERE at.article_id = " + id
	if kind == "cluster" {
		topicSource = `FROM story_cluster_articles m JOIN article_topics at ON at.article_id = m.article_id
			JOIN topics t ON t.id = at.topic_id WHERE m.cluster_id = ` + id
	}
	return `EXISTS (SELECT 1 FROM (SELECT ` + tag + ` AS slug) requested WHERE
		EXISTS (SELECT 1 FROM story_tags st
			WHERE st.kind = '` + kind + `' AND st.target_id = ` + id + ` AND ` + tagTaxonomyMatchSQL("st.tag", "requested.slug") + `)
		OR EXISTS (SELECT 1 ` + topicSource + ` AND ` + tagTaxonomyMatchSQL("t.slug", "requested.slug") + `))`
}

func (s *StreamService) setCanonicalTagFollow(ctx context.Context, slug string, follow bool) error {
	requested := `WITH requested AS (SELECT ` + canonicalTagSQL("input.slug") + ` AS slug FROM (SELECT ? AS slug) input) `
	matches := `sf.tag IS NOT NULL AND ` + canonicalTagSQL("sf.tag") + ` = (SELECT slug FROM requested)`
	if !follow {
		_, err := s.db.Exec(ctx, requested+`DELETE FROM subject_follows AS sf WHERE `+matches, slug)
		return err
	}
	_, err := s.db.Exec(ctx, requested+`INSERT INTO subject_follows (tag, followed_at)
		SELECT requested.slug, ? FROM requested
		WHERE NOT EXISTS (SELECT 1 FROM subject_follows sf WHERE `+matches+`)`, slug, db.Now())
	return err
}

var followedSubjectTaxonomySQL = followedSubjectWindowSQL + `, terms AS (
	SELECT r.kind, r.id, r.published, t.slug AS term
	FROM article_topics at JOIN topics t ON t.id = at.topic_id
	LEFT JOIN story_cluster_articles m ON m.article_id = at.article_id
	JOIN recent r ON r.kind = CASE WHEN m.cluster_id IS NULL THEN 'article' ELSE 'cluster' END
		AND r.id = COALESCE(m.cluster_id, at.article_id)
	UNION
	SELECT r.kind, r.id, r.published, st.tag
	FROM recent r JOIN story_tags st ON st.kind = r.kind AND st.target_id = r.id WHERE ?
), followed AS (
	SELECT sf.followed_at, COALESCE(sf.tag, t.slug) AS slug, COALESCE(t.name, ` + canonicalTagSQL("sf.tag") + `) AS label
	FROM subject_follows sf LEFT JOIN topics t ON t.id = sf.topic_id
)
SELECT DISTINCT term.kind, term.id, f.label
FROM followed f JOIN terms term
	ON ((SELECT include_history FROM follow_window) OR term.published > f.followed_at)
	AND ` + tagTaxonomyMatchSQL("term.term", "f.slug") + `
ORDER BY 1, 2, 3
`
