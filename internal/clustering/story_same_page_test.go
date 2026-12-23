package clustering

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
)

func TestStoryClustererJoinsTheSamePageWithoutAsking(t *testing.T) {
	const page = "https://news.example/story"
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	for name, test := range map[string]struct {
		firstURL    string
		firstAge    time.Duration
		sameFeed    bool
		repeatsPage bool // the sharing feed has another entry at this address
		firstTwice  bool // the original feed has another entry at this address
		manual      bool
		noEmbedding bool
		wantJoin    bool
	}{
		"shared weeks later":              {firstURL: page, firstAge: 20 * 24 * time.Hour, wantJoin: true},
		"shared months later":             {firstURL: page, firstAge: 40 * 24 * time.Hour},
		"another page":                    {firstURL: page + "-two", firstAge: time.Hour},
		"home page":                       {firstURL: "https://news.example/", firstAge: 5 * 24 * time.Hour},
		"same feed":                       {firstURL: page, firstAge: 5 * 24 * time.Hour, sameFeed: true},
		"feed that reuses one page often": {firstURL: page, firstAge: 5 * 24 * time.Hour, repeatsPage: true},
		"original feed reuses one page":   {firstURL: page, firstAge: 5 * 24 * time.Hour, firstTwice: true},
		"page saved by address":           {firstURL: page, firstAge: 5 * 24 * time.Hour, manual: true},
		"original is not embedded yet":    {firstURL: page, firstAge: 5 * 24 * time.Hour, noEmbedding: true, wantJoin: true},
	} {
		t.Run(name, func(t *testing.T) {
			pool := db.NewTestDB(t)
			insert := func(feedID int64, title, pageURL string, publishedAt time.Time, vector []float32) int64 {
				id := storyTestInsertArticle(t, pool, storyTestArticleInput{
					FeedID: feedID, Title: title, URL: pageURL, CanonicalURL: pageURL, ContentText: title, PublishedAt: publishedAt,
				})
				if vector != nil {
					storyTestInsertEmbedding(t, pool, id, "test-embed", vector)
				}
				return id
			}
			original := storyTestFeed(t, pool, "Original", "https://news.example/rss")
			shares := storyTestFeed(t, pool, "Shares", "https://keep.example/rss?token=hush")
			if test.sameFeed {
				shares = original
			}
			secondURL := page
			if name == "home page" {
				secondURL = test.firstURL
			}
			if test.manual {
				if err := pool.QueryRow(context.Background(), `SELECT id FROM feeds WHERE kind = 'manual'`).Scan(&original); err != nil {
					t.Fatal(err)
				}
			}
			vector := []float32{1, 0, 0}
			if test.noEmbedding {
				vector = nil
			}
			first := insert(original, "First", test.firstURL, now.Add(-test.firstAge), vector)
			if test.firstTwice {
				insert(original, "Later entry", page, now.Add(-4*24*time.Hour), []float32{0, 0, 1})
			}
			if test.repeatsPage {
				insert(shares, "Earlier entry", page, now.Add(-60*24*time.Hour), []float32{0, 0, 1})
			}
			second := insert(shares, "Second", secondURL, now, []float32{0, 1, 0})

			decider := &storyFakeDecider{}
			clusterer := NewStoryClusterer(pool, decider, &storyFakeEnqueuer{}, StoryConfig{EmbedModel: "test-embed", DeciderModel: "test-decider"})
			clusterID, err := clusterer.ClusterArticle(context.Background(), second)
			if err != nil {
				t.Fatal(err)
			}
			if (clusterID != 0) != test.wantJoin {
				t.Fatalf("cluster = %d, want joined = %t", clusterID, test.wantJoin)
			}
			if decider.calls != 0 {
				t.Errorf("asked the model %d times, want 0", decider.calls)
			}
			if test.wantJoin {
				if score := storyTestMatchScore(t, pool, clusterID, first); score != 1 {
					t.Errorf("match score = %v, want 1", score)
				}
			}
		})
	}
}

// A better-scoring story must not pull a page away from its own copy.
func TestStoryClustererPrefersTheSamePageInItsStory(t *testing.T) {
	pool := db.NewTestDB(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	insert := func(feedURL, title, pageURL string) int64 {
		id := storyTestInsertArticle(t, pool, storyTestArticleInput{
			FeedID: storyTestFeed(t, pool, title, feedURL), Title: title, URL: pageURL, CanonicalURL: pageURL, ContentText: title, PublishedAt: now,
		})
		storyTestInsertEmbedding(t, pool, id, "test-embed", []float32{1, 0, 0})
		return id
	}
	first := insert("https://a.example/rss", "First", "https://news.example/story")
	related := insert("https://b.example/rss", "Related", "https://b.example/related")
	clusterer := NewStoryClusterer(pool, &storyFakeDecider{scoresByCall: []map[string]float64{{"cand_1": 0.9}}}, &storyFakeEnqueuer{},
		StoryConfig{EmbedModel: "test-embed", DeciderModel: "test-decider"})
	storyID, err := clusterer.ClusterArticle(ctx, related)
	if err != nil || storyID == 0 {
		t.Fatalf("ClusterArticle(related) = %d, %v", storyID, err)
	}
	insert("https://c.example/rss", "Tempting", "https://c.example/tempting")
	shared := insert("https://keep.example/rss?token=hush", "Shared", "https://news.example/story")
	if got, err := clusterer.ClusterArticle(ctx, shared); err != nil || got != storyID {
		t.Fatalf("ClusterArticle(shared) = %d, %v; want story %d with article %d", got, err, storyID, first)
	}
	if row := storyTestLoadCluster(t, pool, storyID); row.ArticleCount != 3 || row.DistinctFeedCount != 3 {
		t.Errorf("story = %+v, want 3 articles from 3 feeds", row)
	}
}

// A private feed's address is its password, so it must not reach the model.
func TestStoryDecisionStateHidesFeedAddresses(t *testing.T) {
	state, _ := storyDecisionState(storyEmbeddedArticle{title: "New"}, []storyCandidate{
		{kind: "article", title: "Old", feedURL: "https://hush:hush@keep.example:8443/hush/rss?token=hush"},
		{kind: "article", title: "Older", feedURL: "://hush"},
	})
	if strings.Contains(state, "hush") || !strings.Contains(state, "Feed: keep.example\n") {
		t.Errorf("state = %q, want only the site name of the feed", state)
	}
}
