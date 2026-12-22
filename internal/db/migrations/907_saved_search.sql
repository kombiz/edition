-- Search saved articles by where they came from, who wrote them and the
-- reader's own note. articles_fts already covers their title and text.
CREATE VIEW saved_article_details AS
SELECT a.id, a.feed_id,
    -- The source name Saved shows, without its generic "Saved" fallback.
    CASE WHEN f.kind IN ('manual', 'social') AND json_valid(COALESCE(a.source_meta, 'null'))
        THEN COALESCE(NULLIF(json_extract(a.source_meta, '$.site_name'), ''), NULLIF(json_extract(a.source_meta, '$.domain'), ''),
            CASE WHEN f.kind = 'social' THEN f.title ELSE '' END)
        ELSE f.title END AS source,
    COALESCE(a.author, '') AS author,
    CASE WHEN json_valid(COALESCE(a.source_meta, 'null'))
        THEN COALESCE(json_extract(a.source_meta, '$.note'), '') ELSE '' END AS note
FROM articles a JOIN feeds f ON f.id = a.feed_id
WHERE a.is_saved = 1;

CREATE VIRTUAL TABLE saved_articles_fts USING fts5(source, author, note, tokenize='porter unicode61');

INSERT INTO saved_articles_fts (rowid, source, author, note)
SELECT id, source, author, note FROM saved_article_details;

CREATE TRIGGER saved_articles_fts_after_insert AFTER INSERT ON articles WHEN new.is_saved = 1 BEGIN
    INSERT INTO saved_articles_fts (rowid, source, author, note)
    SELECT id, source, author, note FROM saved_article_details WHERE id = new.id;
END;

CREATE TRIGGER saved_articles_fts_after_update AFTER UPDATE OF is_saved, feed_id, author, source_meta ON articles
WHEN old.is_saved = 1 OR new.is_saved = 1 BEGIN
    DELETE FROM saved_articles_fts WHERE rowid = old.id;
    INSERT INTO saved_articles_fts (rowid, source, author, note)
    SELECT id, source, author, note FROM saved_article_details WHERE id = new.id;
END;

CREATE TRIGGER saved_articles_fts_after_delete AFTER DELETE ON articles WHEN old.is_saved = 1 BEGIN
    DELETE FROM saved_articles_fts WHERE rowid = old.id;
END;

CREATE TRIGGER saved_articles_fts_after_feed_rename AFTER UPDATE OF title ON feeds WHEN old.title IS NOT new.title BEGIN
    DELETE FROM saved_articles_fts WHERE rowid IN (SELECT id FROM articles WHERE is_saved = 1 AND feed_id = new.id);
    INSERT INTO saved_articles_fts (rowid, source, author, note)
    SELECT id, source, author, note FROM saved_article_details WHERE feed_id = new.id;
END;

-- Story copies: search the publisher too. FTS5 cannot add a column, so rebuild.
DROP TRIGGER story_copy_fts_after_insert;
DROP TRIGGER story_copy_fts_after_delete;
DROP TABLE story_copy_fts;
CREATE VIRTUAL TABLE story_copy_fts USING fts5(
    title,
    publisher,
    author,
    body,
    quoted_text,
    content='story_copy_parts',
    content_rowid='id',
    tokenize='porter unicode61'
);
INSERT INTO story_copy_fts (story_copy_fts) VALUES ('rebuild');

CREATE TRIGGER story_copy_fts_after_insert AFTER INSERT ON story_copy_parts BEGIN
    INSERT INTO story_copy_fts (rowid, title, publisher, author, body, quoted_text)
    VALUES (new.id, new.title, new.publisher, new.author, new.body, new.quoted_text);
END;

CREATE TRIGGER story_copy_fts_after_delete AFTER DELETE ON story_copy_parts BEGIN
    INSERT INTO story_copy_fts (story_copy_fts, rowid, title, publisher, author, body, quoted_text)
    VALUES ('delete', old.id, old.title, old.publisher, old.author, old.body, old.quoted_text);
END;
