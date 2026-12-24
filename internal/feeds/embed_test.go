package feeds

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/obra/edition/internal/db"
)

// embedSite answers every request with one oEmbed reply and records the
// address that was asked for.
type embedSite struct {
	status int
	body   string
	asked  []string
}

func (s *embedSite) RoundTrip(r *http.Request) (*http.Response, error) {
	s.asked = append(s.asked, r.URL.String())
	return &http.Response{
		StatusCode: s.status,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(s.body)),
		Request:    r,
	}, nil
}

const (
	videoReply = `{"type":"video","title":"Crane <rebuild>","author_name":"Harbor Workshop","provider_name":"YouTube",
		"thumbnail_url":"https://i.ytimg.com/vi/zz/hqdefault.jpg","height":null,"html":"<iframe src=\"https://www.youtube.com/embed/zz\"></iframe>"}`
	postReply = `{"type":"rich","author_name":"Priya Example","provider_name":"X",
		"html":"<blockquote><p>The night ferry now runs every 20 minutes.</p>&mdash; Priya Example (@priya) <a href=\"https://x.com/priya/status/1\">December 1, 2026</a></blockquote><script src=\"https://x.com/w.js\"></script>"}`
)

func TestExtractFromURLReadsVideosAndPosts(t *testing.T) {
	video := &embedSite{status: 200, body: videoReply}
	page := ExtractFromURL(context.Background(), &http.Client{Transport: video}, "https://www.youtube.com/watch?v=zz&t=10")
	if want := "https://www.youtube.com/oembed?format=json&url=https%3A%2F%2Fwww.youtube.com%2Fwatch%3Fv%3Dzz%26t%3D10"; len(video.asked) != 1 || video.asked[0] != want {
		t.Errorf("asked %v, want only %s", video.asked, want)
	}
	if page.Status != "ok" || page.Title != "Crane <rebuild>" || page.TitleSource != "extracted" || page.Author != "Harbor Workshop" {
		t.Errorf("video page = %+v", page)
	}
	if page.ExtractedText != "Video by Harbor Workshop on YouTube" {
		t.Errorf("video text = %q", page.ExtractedText)
	}
	if page.ImageURL != "https://i.ytimg.com/vi/zz/hqdefault.jpg" || !strings.Contains(page.ExtractedHTML, page.ImageURL) ||
		!strings.Contains(page.ExtractedHTML, `href="https://www.youtube.com/watch?v=zz&amp;t=10"`) || strings.Contains(page.ExtractedHTML, "iframe") {
		t.Errorf("video image %q, html %s", page.ImageURL, page.ExtractedHTML)
	}

	post := &embedSite{status: 200, body: postReply}
	page = ExtractFromURL(context.Background(), &http.Client{Transport: post}, "https://x.com/priya/status/1")
	if page.Status != "ok" || page.Title != "Priya Example: The night ferry now runs every 20 minutes." {
		t.Errorf("post status %q, title %q", page.Status, page.Title)
	}
	if !strings.HasPrefix(page.ExtractedText, "The night ferry now runs every 20 minutes.") || strings.Contains(page.ExtractedHTML, "script") {
		t.Errorf("post html %s", page.ExtractedHTML)
	}
}

func TestExtractFromURLVideoGoneNeverReadsThePage(t *testing.T) {
	site := &embedSite{status: 404, body: "Not Found"}
	page := ExtractFromURL(context.Background(), &http.Client{Transport: site}, "https://vimeo.com/123")
	if page.Status != "failed" || page.ErrorMessage != "HTTP 404 Not Found" || page.ExtractedText != "" || len(site.asked) != 1 {
		t.Errorf("page = %+v, asked %v", page, site.asked)
	}
}

func TestHydrateArticleKeepsTheTitleOfADeletedPost(t *testing.T) {
	d := db.NewTestDB(t)
	const address = "https://www.reddit.com/r/ferries/comments/zz/"
	id := seedArticle(t, d, address, nil, "")
	if _, err := d.Exec(context.Background(), `UPDATE articles SET title = url WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	site := &embedSite{status: 200, body: `{"type":"rich","title":"[deleted by user]","author_name":"[deleted]","html":"<blockquote>[deleted by user]</blockquote>"}`}
	if err := NewHydrator(d, &http.Client{Transport: site}).HydrateArticle(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if got := loadArticleState(t, d, id); got.title != address || got.extractionStatus != "failed" || got.extractedText != "" {
		t.Errorf("state = %+v, want the address kept as title and no text", got)
	}
}

func TestEmbedEndpoint(t *testing.T) {
	for address, want := range map[string]string{
		"https://youtu.be/zz?si=abc":                          "www.youtube.com",
		"https://m.youtube.com/watch?app=desktop&v=zz":        "www.youtube.com",
		"https://www.youtube.com/shorts/zz":                   "www.youtube.com",
		"https://www.youtube.com/@harbor":                     "",
		"https://vimeo.com/123/abc":                           "vimeo.com",
		"https://vimeo.com/blog/post/tips":                    "",
		"https://twitter.com/priya/status/1":                  "publish.x.com",
		"https://x.com/priya":                                 "",
		"https://bsky.app/profile/a.example/post/3zz":         "embed.bsky.app",
		"https://www.reddit.com/r/ferries/comments/zz/title/": "www.reddit.com",
		"https://notyoutube.com/watch?v=zz":                   "",
		"https://news.example/?u=https://youtu.be/zz":         "",
	} {
		got := embedEndpoint(address)
		if want == "" && got != "" || want != "" && !strings.HasPrefix(got, "https://"+want+"/") {
			t.Errorf("embedEndpoint(%q) = %q, want host %q", address, got, want)
		}
	}
}

func TestHydrateArticleReplacesAnAddressUsedAsTitle(t *testing.T) {
	d := db.NewTestDB(t)
	const address = "https://youtu.be/zz"
	id := seedArticle(t, d, address, nil, "")
	h := NewHydrator(d, &http.Client{Transport: &embedSite{status: 200, body: videoReply}})
	for _, step := range []struct{ stored, want string }{
		{address, "Crane <rebuild>"},
		{"My own headline", "My own headline"},
	} {
		if _, err := d.Exec(context.Background(), `UPDATE articles SET title = ? WHERE id = ?`, step.stored, id); err != nil {
			t.Fatal(err)
		}
		if err := h.HydrateArticle(context.Background(), id); err != nil {
			t.Fatal(err)
		}
		if got := loadArticleState(t, d, id).title; got != step.want {
			t.Errorf("title %q became %q, want %q", step.stored, got, step.want)
		}
	}
}
