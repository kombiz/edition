-- What happened when the reader sent a story copy to intaked. One row per copy.
-- An empty error means it arrived. Intaked keeps its document when a copy is
-- deleted here.
CREATE TABLE story_copy_sends (
    copy_id INTEGER PRIMARY KEY REFERENCES story_copies(id) ON DELETE CASCADE,
    document_id TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    partly_searchable INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL
);
