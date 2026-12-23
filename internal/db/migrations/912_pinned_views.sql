-- Views the reader pinned: one subject with a filter and a sort. Its name comes
-- from the topic, feed or tag, so a rename there shows up here.
CREATE TABLE pinned_views (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    scope TEXT NOT NULL CHECK (scope IN ('all', 'topic', 'feed', 'saved')),
    topic_id INTEGER REFERENCES topics(id) ON DELETE CASCADE,
    feed_id INTEGER REFERENCES feeds(id) ON DELETE CASCADE,
    tag TEXT NOT NULL DEFAULT '',
    filter TEXT NOT NULL CHECK (filter IN ('unread', 'all')),
    sort TEXT NOT NULL CHECK (sort IN ('ranked', 'chrono')),
    pinned_at TEXT NOT NULL,
    CHECK ((scope = 'topic') = (topic_id IS NOT NULL)),
    CHECK ((scope = 'feed') = (feed_id IS NOT NULL)),
    CHECK (scope IN ('topic', 'feed') OR tag <> '')
);
CREATE UNIQUE INDEX idx_pinned_views_same ON pinned_views
    (scope, COALESCE(topic_id, 0), COALESCE(feed_id, 0), tag, filter, sort);
CREATE INDEX idx_pinned_views_topic ON pinned_views (topic_id);
CREATE INDEX idx_pinned_views_feed ON pinned_views (feed_id);
