-- One identity per personal library. Rotate generation when restoring a
-- snapshot so an old device cannot apply decisions to a different history.
CREATE TABLE offline_library (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    library_id TEXT NOT NULL,
    generation TEXT NOT NULL
);
INSERT INTO offline_library VALUES (1, lower(hex(randomblob(16))), lower(hex(randomblob(16))));

ALTER TABLE articles ADD COLUMN read_revision INTEGER NOT NULL DEFAULT 0;
ALTER TABLE articles ADD COLUMN content_revision INTEGER NOT NULL DEFAULT 0;

-- A deliberate "mark unread" matters even if the row was already unread.
-- Saves and extraction also touch state_updated_at, so it cannot guard reads.
CREATE TRIGGER offline_read_decision AFTER UPDATE OF is_read ON articles
BEGIN
    UPDATE articles SET read_revision = OLD.read_revision + 1 WHERE id = NEW.id;
END;
CREATE TRIGGER offline_text_change AFTER UPDATE OF extracted_text, content_text ON articles
WHEN OLD.extracted_text IS NOT NEW.extracted_text OR OLD.content_text IS NOT NEW.content_text
BEGIN
    UPDATE articles SET content_revision = OLD.content_revision + 1 WHERE id = NEW.id;
END;

-- Keep one position per live item. Updating its position moves it past any
-- scan in progress, where the next scan can pick it up. Deletions are
-- reconciled by ID, so pruning does not leave a permanent deletion log.
CREATE TABLE offline_items (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    article_id INTEGER UNIQUE REFERENCES articles(id) ON DELETE CASCADE,
    feed_id INTEGER UNIQUE REFERENCES feeds(id) ON DELETE CASCADE,
    CHECK ((article_id IS NULL) != (feed_id IS NULL))
);
INSERT INTO offline_items(feed_id) SELECT id FROM feeds;
INSERT INTO offline_items(article_id) SELECT id FROM articles ORDER BY is_saved DESC, is_read, published_at DESC, id DESC;

CREATE TRIGGER offline_feed_add AFTER INSERT ON feeds
BEGIN
    INSERT INTO offline_items(feed_id) VALUES (NEW.id);
END;
-- Polls can assign title to its existing value on every successful fetch.
CREATE TRIGGER offline_feed_change AFTER UPDATE OF title, kind, category_id, unsubscribed_at ON feeds
WHEN OLD.title != NEW.title OR OLD.kind != NEW.kind
  OR OLD.category_id IS NOT NEW.category_id OR OLD.unsubscribed_at IS NOT NEW.unsubscribed_at
BEGIN
    INSERT INTO offline_items(feed_id) VALUES (NEW.id)
    ON CONFLICT(feed_id) DO UPDATE SET seq = excluded.seq;
END;
CREATE TRIGGER offline_category_change AFTER UPDATE OF name ON categories
BEGIN
    INSERT INTO offline_items(feed_id) SELECT id FROM feeds WHERE category_id = NEW.id
    ON CONFLICT(feed_id) DO UPDATE SET seq = excluded.seq;
END;

CREATE TRIGGER offline_article_add AFTER INSERT ON articles
BEGIN
    INSERT INTO offline_items(article_id) VALUES (NEW.id);
    INSERT INTO offline_items(feed_id) SELECT NEW.feed_id WHERE NOT NEW.is_read
    ON CONFLICT(feed_id) DO UPDATE SET seq = excluded.seq;
END;
CREATE TRIGGER offline_article_change AFTER UPDATE OF title, published_at, content_revision, read_revision, is_saved, saved_at, feed_id ON articles
BEGIN
    INSERT INTO offline_items(article_id) VALUES (NEW.id)
    ON CONFLICT(article_id) DO UPDATE SET seq = excluded.seq;
END;
CREATE TRIGGER offline_unread_change AFTER UPDATE OF is_read, feed_id ON articles
WHEN NEW.is_read != OLD.is_read OR NEW.feed_id != OLD.feed_id
BEGIN
    INSERT INTO offline_items(feed_id) SELECT id FROM feeds WHERE id IN (OLD.feed_id, NEW.feed_id)
    ON CONFLICT(feed_id) DO UPDATE SET seq = excluded.seq;
END;
CREATE TRIGGER offline_unread_delete AFTER DELETE ON articles WHEN NOT OLD.is_read
BEGIN
    INSERT INTO offline_items(feed_id) SELECT id FROM feeds WHERE id = OLD.feed_id
    ON CONFLICT(feed_id) DO UPDATE SET seq = excluded.seq;
END;

CREATE TRIGGER offline_source_add AFTER INSERT ON story_cluster_articles
BEGIN
    INSERT INTO offline_items(article_id) VALUES (NEW.article_id)
    ON CONFLICT(article_id) DO UPDATE SET seq = excluded.seq;
END;
CREATE TRIGGER offline_source_change AFTER UPDATE OF cluster_id, article_id ON story_cluster_articles
BEGIN
    INSERT INTO offline_items(article_id) SELECT id FROM articles WHERE id IN (OLD.article_id, NEW.article_id)
    ON CONFLICT(article_id) DO UPDATE SET seq = excluded.seq;
END;
CREATE TRIGGER offline_source_remove AFTER DELETE ON story_cluster_articles
BEGIN
    INSERT INTO offline_items(article_id) SELECT id FROM articles WHERE id = OLD.article_id
    ON CONFLICT(article_id) DO UPDATE SET seq = excluded.seq;
END;
CREATE TRIGGER offline_headline_change AFTER UPDATE OF headline ON story_clusters
WHEN OLD.headline != NEW.headline
BEGIN
    INSERT INTO offline_items(article_id) SELECT article_id FROM story_cluster_articles WHERE cluster_id = NEW.id
    ON CONFLICT(article_id) DO UPDATE SET seq = excluded.seq;
END;
