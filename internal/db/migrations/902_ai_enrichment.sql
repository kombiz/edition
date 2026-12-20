CREATE TABLE story_ai_enrichment (
    kind TEXT NOT NULL CHECK (kind IN ('cluster', 'article')),
    target_id INTEGER NOT NULL,
    ai_headline TEXT NOT NULL DEFAULT '',
    ai_tags_json TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(ai_tags_json)),
    model TEXT NOT NULL DEFAULT '',
    prompt_hash TEXT NOT NULL DEFAULT '',
    enriched_at TEXT,
    updated_at TEXT,
    PRIMARY KEY (kind, target_id)
);

CREATE TRIGGER story_ai_enrichment_article_delete AFTER DELETE ON articles BEGIN
    DELETE FROM story_ai_enrichment WHERE kind = 'article' AND target_id = OLD.id;
END;

CREATE TRIGGER story_ai_enrichment_cluster_delete AFTER DELETE ON story_clusters BEGIN
    DELETE FROM story_ai_enrichment WHERE kind = 'cluster' AND target_id = OLD.id;
END;
