-- Karakeep pages Edition has dealt with because the reader read them here.
-- 'archiving' is saved before the request, so a lost reply is not mistaken for
-- the reader's own archiving. 'archived' means Edition archived the page.
-- 'kept' means it was already archived or is gone, so Edition never undoes it.
-- article_id has no foreign key: cleanup deleting an article is not an unread.
CREATE TABLE karakeep_read_archives (
    bookmark_id TEXT PRIMARY KEY,
    article_id INTEGER NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('archiving', 'archived', 'kept'))
);
