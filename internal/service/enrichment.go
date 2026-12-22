package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/obra/edition/internal/config"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

const JobKindEnrichStory = "enrich_story"

// EnrichmentService schedules and generates optional story metadata.
type EnrichmentService struct {
	db       *db.DB
	queue    model.JobEnqueuer
	llm      model.TextGenerator
	prompts  model.PromptResolver
	model    string
	features config.Features
}

func NewEnrichmentService(d *db.DB, queue model.JobEnqueuer, llm model.TextGenerator, prompts model.PromptResolver, modelName string, features config.Features) *EnrichmentService {
	return &EnrichmentService{db: d, queue: queue, llm: llm, prompts: prompts, model: modelName, features: features}
}

type enrichmentJob struct {
	Kind           string `json:"kind"`
	ID             int64  `json:"id"`
	StandaloneOnly bool   `json:"standalone_only,omitempty"`
}

func (j enrichmentJob) targetSQL() (string, error) {
	if j.ID <= 0 {
		return "", ErrInvalidInput
	}
	switch j.Kind {
	case "cluster":
		return "SELECT 1 FROM story_clusters WHERE id = ?", nil
	case "article":
		query := "SELECT 1 FROM articles WHERE id = ?"
		if j.StandaloneOnly {
			query += " AND NOT EXISTS (SELECT 1 FROM story_cluster_articles WHERE article_id = articles.id)"
		}
		return query, nil
	default:
		return "", ErrInvalidInput
	}
}

// Enqueue validates the target. Background article jobs skip clustered members.
func (s *EnrichmentService) Enqueue(ctx context.Context, kind string, id int64, standaloneOnly bool) error {
	if s == nil {
		return nil
	}
	job := enrichmentJob{Kind: kind, ID: id, StandaloneOnly: standaloneOnly}
	target, err := job.targetSQL()
	if err != nil {
		return err
	}
	var exists bool
	if err := s.db.QueryRow(ctx, "SELECT EXISTS ("+target+")", id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		if standaloneOnly {
			return nil
		}
		return ErrNotFound
	}
	// Queue dedupe keys persist after completion. Resolve the current inputs
	// in the worker so the same story can be refreshed after a prompt edit.
	return s.queue.Enqueue(ctx, JobKindEnrichStory, "", job)
}

func (s *EnrichmentService) RunJob(ctx context.Context, payload []byte) error {
	if s == nil {
		// Pending work from a deployment with enrichment enabled.
		return nil
	}
	var job enrichmentJob
	if err := json.Unmarshal(payload, &job); err != nil {
		return err
	}
	target, err := job.targetSQL()
	if err != nil {
		return err
	}
	input, err := s.sourceInput(ctx, job, target)
	if err != nil || input == "" {
		return err
	}

	var headlinePrompt, tagsPrompt string
	if s.features.AIHeadlines {
		headlinePrompt, err = s.prompts.ResolvePrompt(ctx, model.PromptAIHeadline)
		if err != nil {
			return err
		}
	}
	if s.features.AITags {
		tagsPrompt, err = s.prompts.ResolvePrompt(ctx, model.PromptAITags)
		if err != nil {
			return err
		}
	}
	fingerprint, err := json.Marshal([]string{s.model, headlinePrompt, tagsPrompt, input})
	if err != nil {
		return err
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(fingerprint))
	var previousHash string
	err = s.db.QueryRow(ctx, `SELECT prompt_hash FROM story_ai_enrichment WHERE kind = ? AND target_id = ?`, job.Kind, job.ID).Scan(&previousHash)
	if err != nil && !errors.Is(err, db.ErrNoRows) {
		return err
	}
	if hash == previousHash {
		return nil
	}

	var headline string
	tagsJSON := []byte("[]")
	if s.features.AIHeadlines {
		headline, err = s.generateHeadline(ctx, headlinePrompt, input)
		if err != nil {
			return fmt.Errorf("generate AI headline: %w", err)
		}
	}
	if s.features.AITags {
		if s.features.TagTaxonomy {
			hint, err := knownTagHint(ctx, s.db, input)
			if err != nil {
				return err
			}
			if hint != "" {
				tagsPrompt += "\nPrefer these established tags when they fit. Introduce a new tag when needed. Existing tags: " + hint
			}
		}
		tags, err := s.generateTags(ctx, tagsPrompt, input)
		if err != nil {
			return fmt.Errorf("generate AI tags: %w", err)
		}
		if s.features.TagTaxonomy {
			aliases, err := loadTagAliases(ctx, s.db)
			if err != nil {
				return err
			}
			tags = canonicalTags(tags, aliases)
		}
		tagsJSON, err = json.Marshal(tags)
		if err != nil {
			return err
		}
	}

	now := db.Now()
	res, err := s.db.Exec(ctx, `
		INSERT INTO story_ai_enrichment (kind, target_id, ai_headline, ai_tags_json, model, prompt_hash, enriched_at, updated_at)
		SELECT ?, ?, ?, ?, ?, ?, ?, ? WHERE EXISTS (`+target+`)
		ON CONFLICT(kind, target_id) DO UPDATE SET
			ai_headline = CASE WHEN ? THEN excluded.ai_headline ELSE story_ai_enrichment.ai_headline END,
			ai_tags_json = CASE WHEN ? THEN excluded.ai_tags_json ELSE story_ai_enrichment.ai_tags_json END,
			model = excluded.model,
			prompt_hash = excluded.prompt_hash,
			enriched_at = excluded.enriched_at,
			updated_at = excluded.updated_at
		WHERE story_ai_enrichment.prompt_hash = ?`,
		job.Kind, job.ID, headline, string(tagsJSON), s.model, hash, now, now, job.ID,
		// A refresh with nothing usable keeps what the story had.
		headline != "", string(tagsJSON) != "[]", previousHash)
	if err != nil {
		return err
	}
	if count, err := res.RowsAffected(); err != nil {
		return err
	} else if count == 0 {
		// The target changed during generation. On retry, re-read current
		// sources and prompts or skip a target that has gone away.
		return errors.New("AI enrichment target changed during generation")
	}
	return nil
}

const maxAIHeadlineLength = 90

// generateHeadline asks once more when the model misses the length limit. After
// that it returns no headline, so readers see the publisher's own.
func (s *EnrichmentService) generateHeadline(ctx context.Context, prompt, input string) (string, error) {
	ask := prompt
	for range 2 {
		var result struct{ Headline string }
		if err := s.llm.GenerateJSON(ctx, s.model, ask, input, &result); err != nil {
			return "", err
		}
		headline := strings.Join(strings.Fields(result.Headline), " ")
		length := utf8.RuneCountInString(headline)
		if length > 0 && length <= maxAIHeadlineLength {
			return headline, nil
		}
		if length > 0 {
			ask = fmt.Sprintf("%s\nThis headline is too long at %d characters: %q\nRewrite it in at most 12 words and 80 characters.", prompt, length, headline)
		}
	}
	return "", nil
}

// generateTags asks once more when it gets fewer than two usable tags, then
// keeps what there is.
func (s *EnrichmentService) generateTags(ctx context.Context, prompt, input string) ([]string, error) {
	tags := []string{}
	for range 2 {
		var result struct{ Tags []string }
		if err := s.llm.GenerateJSON(ctx, s.model, prompt, input, &result); err != nil {
			return nil, err
		}
		if next := normalizeAITags(result.Tags); len(next) > len(tags) {
			tags = next
		}
		if len(tags) >= 2 {
			break
		}
	}
	return tags, nil
}

func (s *EnrichmentService) sourceInput(ctx context.Context, job enrichmentJob, target string) (string, error) {
	const sourceColumns = `SELECT a.title, substr(COALESCE(NULLIF(a.extracted_text, ''), a.content_text, ''), 1, 1800) FROM articles a`
	query := sourceColumns + " WHERE a.id = ? AND EXISTS (" + target + ")"
	args := []any{job.ID, job.ID}
	if job.Kind == "cluster" {
		query = sourceColumns + `
			JOIN story_cluster_articles sca ON sca.article_id = a.id
			WHERE sca.cluster_id = ? ORDER BY a.published_at DESC, a.id DESC LIMIT 8`
		args = []any{job.ID}
	}
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var input strings.Builder
	for rows.Next() {
		var title, body string
		if err := rows.Scan(&title, &body); err != nil {
			return "", err
		}
		if strings.TrimSpace(title+body) != "" {
			fmt.Fprintf(&input, "Title: %s\nSource text: %s\n\n", title, body)
		}
	}
	return input.String(), rows.Err()
}

func normalizeAITags(raw []string) []string {
	var tags []string
	seen := make(map[string]bool)
	for _, value := range raw {
		if strings.Contains(value, "://") || strings.Contains(value, "@") || utf8.RuneCountInString(value) > 56 {
			continue
		}
		parts := strings.FieldsFunc(strings.ToLower(value), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})
		tag := strings.Join(parts, "-")
		if utf8.RuneCountInString(tag) < 2 || strings.IndexFunc(tag, unicode.IsLetter) == -1 || seen[tag] {
			continue
		}
		tags = append(tags, tag)
		seen[tag] = true
		if len(tags) == 5 {
			break
		}
	}
	return tags
}

func loadStoryEnrichment(ctx context.Context, d *db.DB, features config.Features, kind string, id int64) (string, []string, error) {
	if !features.AIHeadlines && !features.AITags {
		return "", nil, nil
	}
	var headline, tagsJSON string
	err := d.QueryRow(ctx, `SELECT ai_headline, ai_tags_json FROM story_ai_enrichment WHERE kind = ? AND target_id = ?`, kind, id).Scan(&headline, &tagsJSON)
	if errors.Is(err, db.ErrNoRows) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	headline, tags, err := visibleStoryEnrichment(features, headline, tagsJSON)
	if err != nil || !features.TagTaxonomy || len(tags) == 0 {
		return headline, tags, err
	}
	aliases, err := loadTagAliases(ctx, d)
	return headline, canonicalTags(tags, aliases), err
}

// loadStoryTags returns the story's headline with the reader's tags first, for
// copies and exports.
func loadStoryTags(ctx context.Context, d *db.DB, features config.Features, kind string, id int64) (string, []string, error) {
	headline, tags, err := loadStoryEnrichment(ctx, d, features, kind, id)
	if err != nil || !features.AITags {
		return headline, tags, err
	}
	mine, err := loadPersonalTags(ctx, d, features, kind, []int64{id})
	return headline, append(mine[id], withoutTags(tags, mine[id])...), err
}

func visibleStoryEnrichment(features config.Features, headline, tagsJSON string) (string, []string, error) {
	if !features.AIHeadlines {
		headline = ""
	}
	var tags []string
	if features.AITags {
		if err := json.Unmarshal([]byte(tagsJSON), &tags); err != nil {
			return "", nil, err
		}
	}
	return headline, tags, nil
}
