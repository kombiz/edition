CREATE TABLE tag_rules (
    slug TEXT PRIMARY KEY,
    alias_of TEXT,
    parent_slug TEXT,
    CHECK (alias_of IS NULL OR parent_slug IS NULL),
    CHECK (alias_of IS NULL OR alias_of <> slug),
    CHECK (parent_slug IS NULL OR parent_slug <> slug)
);

CREATE VIEW tag_aliases AS
WITH RECURSIVE chain(slug, target) AS (
    SELECT slug, alias_of FROM tag_rules WHERE alias_of IS NOT NULL
    UNION
    SELECT chain.slug, r.alias_of FROM chain JOIN tag_rules r ON r.slug = chain.target
    WHERE r.alias_of IS NOT NULL
)
SELECT chain.slug, chain.target AS canonical
FROM chain LEFT JOIN tag_rules r ON r.slug = chain.target
WHERE r.alias_of IS NULL;

CREATE VIEW tag_ancestry AS
WITH RECURSIVE chain(slug, ancestor) AS (
    SELECT slug, COALESCE(alias_of, parent_slug) FROM tag_rules
    WHERE alias_of IS NOT NULL OR parent_slug IS NOT NULL
    UNION
    SELECT chain.slug, COALESCE(r.alias_of, r.parent_slug)
    FROM chain JOIN tag_rules r ON r.slug = chain.ancestor
    WHERE r.alias_of IS NOT NULL OR r.parent_slug IS NOT NULL
)
SELECT slug, ancestor FROM chain;

INSERT INTO tag_rules (slug, alias_of, parent_slug) VALUES
    ('ai-safety', NULL, NULL),
    ('ai-safety-lawsuit', NULL, 'ai-safety'),
    ('ai-safety-lawsuits', 'ai-safety-lawsuit', NULL);
