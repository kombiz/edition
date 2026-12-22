-- Dated copies of stories. A copy holds its own text and has no foreign key to
-- the story, so it outlives retention, untracking and unsaving.
CREATE TABLE story_copies (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    kind TEXT NOT NULL CHECK (kind IN ('cluster', 'article')),
    target_id INTEGER NOT NULL,
    version INTEGER NOT NULL,
    title TEXT NOT NULL,
    tags TEXT NOT NULL DEFAULT '[]',
    evidence_hash TEXT NOT NULL,
    omitted_reactions INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    UNIQUE (kind, target_id, version)
);

-- One row per passage, so a search result can name the source it came from.
-- 'summary' is Edition's own text. 'source' and 'reaction' are quotes.
CREATE TABLE story_copy_parts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    copy_id INTEGER NOT NULL REFERENCES story_copies(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('summary', 'source', 'reaction')),
    title TEXT NOT NULL DEFAULT '',
    url TEXT NOT NULL DEFAULT '',
    publisher TEXT NOT NULL DEFAULT '',
    author TEXT NOT NULL DEFAULT '',
    published_at TEXT,
    body TEXT NOT NULL DEFAULT '',
    kept TEXT NOT NULL DEFAULT '' CHECK (kept IN ('', 'article', 'feed', 'link')),
    shortened INTEGER NOT NULL DEFAULT 0,
    quoted_author TEXT NOT NULL DEFAULT '',
    quoted_text TEXT NOT NULL DEFAULT '',
    quoted_url TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_story_copy_parts_copy ON story_copy_parts (copy_id, id);

CREATE VIRTUAL TABLE story_copy_fts USING fts5(
    title,
    author,
    body,
    quoted_text,
    content='story_copy_parts',
    content_rowid='id',
    tokenize='porter unicode61'
);

-- Parts are written once and never updated.
CREATE TRIGGER story_copy_fts_after_insert AFTER INSERT ON story_copy_parts BEGIN
    INSERT INTO story_copy_fts (rowid, title, author, body, quoted_text)
    VALUES (new.id, new.title, new.author, new.body, new.quoted_text);
END;

CREATE TRIGGER story_copy_fts_after_delete AFTER DELETE ON story_copy_parts BEGIN
    INSERT INTO story_copy_fts (story_copy_fts, rowid, title, author, body, quoted_text)
    VALUES ('delete', old.id, old.title, old.author, old.body, old.quoted_text);
END;
