-- What the document in intaked was made from, so an unchanged story is not sent
-- again. Empty when the copy it came from is already deleted.
ALTER TABLE story_intaked_documents ADD COLUMN evidence_hash TEXT NOT NULL DEFAULT '';
UPDATE story_intaked_documents SET evidence_hash = COALESCE(
    (SELECT c.evidence_hash FROM story_copies c WHERE c.id = story_intaked_documents.copy_id), '');

-- What automatic sending remembers about a story. Removing a story from intaked
-- deletes its story_intaked_documents row, so the reader's choice lives here and
-- is never cleared. A failed send waits until retry_at.
CREATE TABLE story_intaked_auto_sends (
    kind TEXT NOT NULL CHECK (kind IN ('cluster', 'article')),
    target_id INTEGER NOT NULL,
    removed_at TEXT,
    retry_at TEXT,
    PRIMARY KEY (kind, target_id)
);
