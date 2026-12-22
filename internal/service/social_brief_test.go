package service_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/service"
)

type briefGenerator func(input string, out any) error

func (g briefGenerator) GenerateJSON(_ context.Context, _, _, input string, out any) error {
	return g(input, out)
}

func TestSocialBriefRanksRecentPostsAndResolvesCitations(t *testing.T) {
	d := db.NewTestDB(t)
	now := time.Now().UTC()
	author := insertID(t, d, `INSERT INTO social_accounts (platform, remote_id, handle)
		VALUES ('bluesky', 'author', 'author.example') RETURNING id`)
	muted := insertID(t, d, `INSERT INTO social_accounts (platform, remote_id, handle, muted)
		VALUES ('bluesky', 'muted', 'muted.example', 1) RETURNING id`)
	seed := func(name string, age time.Duration, reposts int, authorID int64) {
		execSeed(t, d, `INSERT INTO social_posts
			(platform, remote_id, author_id, post_url, text, repost_count, posted_at)
			VALUES ('bluesky', ?, ?, ?, ?, ?, ?)`,
			name, authorID, "https://example.com/"+name, name, reposts, db.FormatTime(now.Add(-age)))
	}
	seed("first", time.Hour, 30, author)
	seed("second", time.Minute, 12, author)
	seed("muted", time.Minute, 100, muted)
	seed("unfollowed-backlink", time.Minute, 100, author)
	execSeed(t, d, `UPDATE social_posts SET ingest_origin = 'backlink' WHERE remote_id = 'unfollowed-backlink'`)
	seed("old", 25*time.Hour, 100, author)
	seed("unshared", time.Minute, 0, author)

	llm := briefGenerator(func(input string, out any) error {
		var posts []struct {
			Number int
			Text   string
		}
		if err := json.Unmarshal([]byte(input), &posts); err != nil {
			return err
		}
		if len(posts) != 2 || posts[0].Text != "first" || posts[0].Number != 1 ||
			posts[1].Text != "second" || posts[1].Number != 2 {
			t.Fatalf("unexpected prompt posts: %+v", posts)
		}
		return json.Unmarshal([]byte(`{"takeaways":[{"text":"Two sources reported a change","sources":[1,1,2,300]},{"text":"Uncited","sources":[300]}]}`), out)
	})
	brief, err := service.NewSocialBriefService(d, llm, "test").Generate(context.Background(), "24h")
	if err != nil {
		t.Fatal(err)
	}
	if brief.PostCount != 2 || len(brief.Takeaways) != 1 {
		t.Fatalf("unexpected brief: %+v", brief)
	}
	sources := brief.Takeaways[0].Sources
	if len(sources) != 2 || sources[0].URL != "https://example.com/first" || sources[0].Reposts != 30 ||
		sources[1].URL != "https://example.com/second" {
		t.Fatalf("unexpected resolved citations: %+v", sources)
	}
}
