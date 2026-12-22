package service

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/feeds"
	"github.com/obra/edition/internal/model"
)

type WeeklyBriefing struct {
	Stories []WeeklyBriefingStory `json:"stories"`
}

type WeeklyBriefingStory struct {
	Kind       string                     `json:"kind"`
	ID         int64                      `json:"id"`
	Subjects   []string                   `json:"subjects"`
	Headline   string                     `json:"headline"`
	Excerpt    string                     `json:"excerpt,omitempty"`
	SourceURL  string                     `json:"source_url"`
	SourceName string                     `json:"source_name"`
	Discussion []WeeklyBriefingDiscussion `json:"discussion,omitempty"`
}

type WeeklyBriefingDiscussion struct {
	URL    string `json:"url"`
	Handle string `json:"handle"`
}

// WeeklyBriefing uses the same follow and taxonomy matches as Updates you
// follow. It includes read stories and prioritizes coverage across sources.
func (s *StreamService) WeeklyBriefing(ctx context.Context) (WeeklyBriefing, error) {
	brief := WeeklyBriefing{Stories: []WeeklyBriefingStory{}}
	now := time.Now().UTC()
	since := now.Add(-7 * 24 * time.Hour)
	matches := followedSubjectMatchesSQL
	if s.features.TagTaxonomy {
		matches = followedSubjectTaxonomySQL
	}
	query := `WITH matches AS (` + followedSubjectAllSQL + matches + `),
		top_stories AS (
			SELECT m.kind, m.id, json_group_array(m.label ORDER BY m.label) AS labels
			FROM matches m
			LEFT JOIN story_clusters sc ON m.kind = 'cluster' AND m.id = sc.id
			LEFT JOIN articles a ON m.kind = 'article' AND m.id = a.id
			WHERE COALESCE(sc.last_published_at, a.published_at) <= ?
			GROUP BY m.kind, m.id
			ORDER BY COALESCE(sc.distinct_feed_count, 1) DESC,
				COALESCE(sc.last_published_at, a.published_at) DESC, m.kind, m.id
			LIMIT 12
		)
		SELECT t.kind, t.id, t.labels, COALESCE(sc.headline, a.title),
			COALESCE(sc.overview_html, ''), COALESCE(NULLIF(a.content_text, ''), a.extracted_text, ''),
			a.url, f.title, COALESCE(e.ai_headline, '')
		FROM top_stories t
		LEFT JOIN story_clusters sc ON t.kind = 'cluster' AND t.id = sc.id
		JOIN articles a ON a.id = CASE WHEN t.kind = 'article' THEN t.id ELSE (
			SELECT m.article_id FROM story_cluster_articles m JOIN articles source ON source.id = m.article_id
			WHERE m.cluster_id = t.id ORDER BY source.published_at DESC, source.id DESC LIMIT 1
		) END
		JOIN feeds f ON f.id = a.feed_id
		LEFT JOIN story_ai_enrichment e ON ? AND e.kind = t.kind AND e.target_id = t.id
		ORDER BY COALESCE(sc.distinct_feed_count, 1) DESC,
			COALESCE(sc.last_published_at, a.published_at) DESC, t.kind, t.id`
	stories, err := queryAll(ctx, s.db, query, scanWeeklyBriefingStory,
		db.FormatTime(since), db.FormatTime(since), true, s.features.AITags, db.FormatTime(now), s.features.AIHeadlines)
	if err != nil {
		return brief, err
	}
	brief.Stories = append(brief.Stories, stories...)

	if s.social != nil && len(brief.Stories) > 0 {
		items := make([]model.StreamItem, len(brief.Stories))
		for i, story := range brief.Stories {
			items[i] = model.StreamItem{Kind: story.Kind, ID: story.ID}
		}
		if err := s.social.LoadVoicesForStreamItems(ctx, items); err != nil {
			return brief, err
		}
		for i, item := range items {
			if item.Voices == nil {
				continue
			}
			for _, voice := range item.Voices.InlineVoices {
				if voice.PostURL == "" || voice.PostedAt.Before(since) || voice.PostedAt.After(now) {
					continue
				}
				story := &brief.Stories[i]
				if !slices.ContainsFunc(story.Discussion, func(post WeeklyBriefingDiscussion) bool { return post.URL == voice.PostURL }) {
					story.Discussion = append(story.Discussion, WeeklyBriefingDiscussion{
						URL: voice.PostURL, Handle: voice.Handle,
					})
				}
			}
		}
	}
	return brief, nil
}

func scanWeeklyBriefingStory(row rowScanner) (WeeklyBriefingStory, error) {
	var story WeeklyBriefingStory
	var labels, overview, articleText, aiHeadline string
	if err := row.Scan(&story.Kind, &story.ID, &labels, &story.Headline, &overview, &articleText,
		&story.SourceURL, &story.SourceName, &aiHeadline); err != nil {
		return story, err
	}
	if headline := strings.TrimSpace(aiHeadline); headline != "" {
		story.Headline = headline
	}
	if _, summary := feeds.SanitizeHTML(overview); summary != "" {
		articleText = summary
	}
	story.Excerpt = truncateExcerpt(articleText, 240)
	err := json.Unmarshal([]byte(labels), &story.Subjects)
	return story, err
}
