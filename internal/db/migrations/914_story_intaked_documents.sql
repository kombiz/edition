-- One intaked document per story. Survives copy deletes so a newer copy
-- replaces the existing document, including documents sent before this change
-- whose source_id carried the first copy's hash.
CREATE TABLE story_intaked_documents (
    kind TEXT NOT NULL CHECK (kind IN ('cluster', 'article')),
    target_id INTEGER NOT NULL,
    source_id TEXT NOT NULL,
    document_id TEXT NOT NULL,
    copy_id INTEGER REFERENCES story_copies(id) ON DELETE SET NULL,
    partly_searchable INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (kind, target_id)
);

INSERT INTO story_intaked_documents (kind, target_id, source_id, document_id, copy_id, partly_searchable, updated_at)
SELECT kind, target_id,
       'copy:' || kind || ':' || target_id || ':' || substr(evidence_hash, 1, 16),
       document_id, copy_id, partly_searchable, updated_at
FROM (
    SELECT c.kind, c.target_id, c.evidence_hash, s.document_id, s.copy_id, s.partly_searchable, s.updated_at,
           ROW_NUMBER() OVER (PARTITION BY c.kind, c.target_id ORDER BY s.updated_at DESC, c.version DESC, c.id DESC) AS rn
    FROM story_copy_sends s
    JOIN story_copies c ON c.id = s.copy_id
    WHERE s.error = '' AND s.document_id <> ''
)
WHERE rn = 1;
