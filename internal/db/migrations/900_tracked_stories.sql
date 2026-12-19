-- Tracked living stories synced to Markdown dossiers and Karakeep.
CREATE TABLE IF NOT EXISTS tracked_stories (
    kind TEXT NOT NULL CHECK (kind IN ('cluster', 'article')),
    target_id INTEGER NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    filename TEXT NOT NULL DEFAULT '',
    content_hash TEXT NOT NULL DEFAULT '',
    karakeep_bookmark_id TEXT NOT NULL DEFAULT '',
    last_synced_at TEXT,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    PRIMARY KEY (kind, target_id)
);
