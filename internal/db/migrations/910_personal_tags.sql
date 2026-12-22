-- Tags the reader adds. They belong to articles, so they survive when a story
-- regroups, and the AI job never touches them.
CREATE TABLE personal_tags (
    article_id INTEGER NOT NULL REFERENCES articles(id) ON DELETE CASCADE,
    tag TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (article_id, tag)
) WITHOUT ROWID;
CREATE INDEX idx_personal_tags_tag ON personal_tags (tag);

-- Every tag a story has. A grouped story has the reader's tags on its articles.
CREATE VIEW story_tags AS
SELECT e.kind AS kind, e.target_id AS target_id, t.value AS tag
FROM story_ai_enrichment e JOIN json_each(e.ai_tags_json) t
UNION ALL
SELECT 'article', p.article_id, p.tag FROM personal_tags p
UNION ALL
SELECT 'cluster', m.cluster_id, p.tag
FROM story_cluster_articles m JOIN personal_tags p ON p.article_id = m.article_id;
