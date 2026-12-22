-- Find a saved article by the words of a comment on its story.
CREATE VIRTUAL TABLE social_posts_fts USING fts5(
    text,
    quoted_text,
    content='social_posts',
    content_rowid='id',
    tokenize='porter unicode61'
);
INSERT INTO social_posts_fts (social_posts_fts) VALUES ('rebuild');

CREATE TRIGGER social_posts_fts_after_insert AFTER INSERT ON social_posts BEGIN
    INSERT INTO social_posts_fts (rowid, text, quoted_text) VALUES (new.id, new.text, new.quoted_text);
END;

CREATE TRIGGER social_posts_fts_after_delete AFTER DELETE ON social_posts BEGIN
    INSERT INTO social_posts_fts (social_posts_fts, rowid, text, quoted_text) VALUES ('delete', old.id, old.text, old.quoted_text);
END;

-- Every poll rewrites known posts, mostly with new like counts only.
CREATE TRIGGER social_posts_fts_after_update AFTER UPDATE OF text, quoted_text ON social_posts
WHEN old.text IS NOT new.text OR old.quoted_text IS NOT new.quoted_text BEGIN
    INSERT INTO social_posts_fts (social_posts_fts, rowid, text, quoted_text) VALUES ('delete', old.id, old.text, old.quoted_text);
    INSERT INTO social_posts_fts (rowid, text, quoted_text) VALUES (new.id, new.text, new.quoted_text);
END;
