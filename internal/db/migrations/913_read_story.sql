-- 1 when the reader read this story itself. Clearing many stories at once,
-- unsubscribing and importing also set is_read, but nobody read those pages.
ALTER TABLE articles ADD COLUMN read_story INTEGER NOT NULL DEFAULT 0;

-- Until now only the time tells them apart: reading marks one story at a time.
-- Rows stored as read on arrival carry their fetch or publication time.
UPDATE articles SET read_story = 1
WHERE is_read = 1 AND read_at <> fetched_at AND read_at <> published_at
  AND read_at IN (
    SELECT a.read_at
    FROM articles a
    LEFT JOIN story_cluster_articles m ON m.article_id = a.id
    WHERE a.is_read = 1 AND a.read_at IS NOT NULL
    GROUP BY a.read_at
    HAVING COUNT(DISTINCT COALESCE('story ' || m.cluster_id, 'article ' || a.id)) = 1
  )
  AND NOT EXISTS (
    SELECT 1 FROM feeds f WHERE f.id = articles.feed_id AND f.unsubscribed_at = articles.read_at
  );
