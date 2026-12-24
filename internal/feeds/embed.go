package feeds

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// embedSites are video and social sites whose pages hold no readable article:
// a reader gets the page footer or a robot check. Each one describes a single
// video or post through its public oEmbed address instead.
var embedSites = []struct {
	item     *regexp.Regexp
	endpoint string
}{
	{regexp.MustCompile(`^https?://(?:(?:www|m)\.)?youtube\.com/(?:watch\?|shorts/|live/)|^https?://youtu\.be/[\w-]`), "https://www.youtube.com/oembed?format=json&url="},
	{regexp.MustCompile(`^https?://(?:www\.)?vimeo\.com/\d`), "https://vimeo.com/api/oembed.json?url="},
	{regexp.MustCompile(`^https?://(?:(?:www|mobile)\.)?(?:x|twitter)\.com/\w+/status/\d`), "https://publish.x.com/oembed?omit_script=1&url="},
	{regexp.MustCompile(`^https?://bsky\.app/profile/[^/]+/post/\w`), "https://embed.bsky.app/oembed?format=json&url="},
	{regexp.MustCompile(`^https?://(?:(?:www|old)\.)?reddit\.com/r/\w+/comments/\w`), "https://www.reddit.com/oembed?url="},
}

const maxPostTitleRunes = 100

// embedEndpoint returns the oEmbed address that describes target, or "" when
// target is not a video or post on a known site.
func embedEndpoint(target string) string {
	for _, site := range embedSites {
		if site.item.MatchString(target) {
			return site.endpoint + url.QueryEscape(target)
		}
	}
	return ""
}

// extractEmbed fills page from a site's oEmbed reply. The caller has set the
// fields that come from the address.
func extractEmbed(ctx context.Context, client *http.Client, endpoint string, page ExtractedPage) ExtractedPage {
	page.Status = "failed"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		page.ErrorMessage = "invalid url"
		return page
	}
	request.Header.Set("User-Agent", hydrateUserAgent)
	response, err := client.Do(request)
	if err != nil {
		page.ErrorMessage = sanitizeExtractErrorMessage(err)
		return page
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		page.ErrorMessage = fmt.Sprintf("HTTP %d %s", response.StatusCode, http.StatusText(response.StatusCode))
		return page
	}
	var item struct {
		Type        string `json:"type"`
		Title       string `json:"title"`
		Author      string `json:"author_name"`
		Site        string `json:"provider_name"`
		Description string `json:"description"`
		Thumbnail   string `json:"thumbnail_url"`
		HTML        string `json:"html"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, hydrateMaxBodyBytes)).Decode(&item); err != nil {
		page.ErrorMessage = "no readable content found"
		return page
	}

	body := item.HTML
	if item.Type == "video" {
		// The player is an iframe, which Edition never shows. Link the picture.
		page.ImageURL = SafeHTTPURL(item.Thumbnail)
		body = fmt.Sprintf("<p>Video by %s on %s</p>", html.EscapeString(item.Author), html.EscapeString(item.Site))
		if page.ImageURL != "" {
			body = fmt.Sprintf(`<p><a href="%s"><img src="%s" alt="Watch the video"></a></p>`,
				html.EscapeString(page.FinalURL), html.EscapeString(page.ImageURL)) + body
		}
		for _, line := range strings.Split(item.Description, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				body += "<p>" + html.EscapeString(line) + "</p>"
			}
		}
	}
	if item.Title == "[deleted by user]" {
		body = "" // Reddit still answers for a deleted post.
	}
	page.ExtractedHTML, page.ExtractedText = SanitizeHTML(body)
	if page.ExtractedText == "" {
		page.ErrorMessage = "no readable content found"
		return page
	}

	title := strings.TrimSpace(item.Title)
	if title == "" {
		// A post has no title. Its text ends with a dash and the author.
		text := page.ExtractedText
		if end := strings.LastIndex(text, "— "); end > 0 {
			text = strings.TrimSpace(text[:end])
		}
		if runes := []rune(text); len(runes) > maxPostTitleRunes {
			text = strings.TrimSpace(string(runes[:maxPostTitleRunes])) + "…"
		}
		title = item.Author + ": " + text
	}
	page.Title, page.TitleSource = title, "extracted"
	page.Author = item.Author
	if item.Site != "" {
		page.SiteName = item.Site
	}
	page.Excerpt = page.ExtractedText
	if runes := []rune(page.Excerpt); len(runes) > maxExcerptRunes {
		page.Excerpt = string(runes[:maxExcerptRunes])
	}
	page.LinkedURLs = ExtractLinkedURLs(page.FinalURL, page.ExtractedHTML)
	page.Status = "ok"
	return page
}
