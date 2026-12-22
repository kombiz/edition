CREATE TABLE subject_follows (
    topic_id INTEGER UNIQUE REFERENCES topics(id) ON DELETE CASCADE,
    tag TEXT UNIQUE,
    followed_at TEXT NOT NULL,
    CHECK ((topic_id IS NULL) <> (tag IS NULL))
);
