package service

import (
	"fmt"
	"strings"

	"github.com/obra/edition/internal/feeds"
)

// archiveSourceConnections follows the drawer's matching rules: a source can
// link to another member through its original URL or its canonical URL.
func archiveSourceConnections(sources []archiveSourceRow) []SourceConnection {
	byURL := make(map[string]archiveSourceRow, len(sources))
	for _, source := range sources {
		if source.url != "" {
			byURL[source.url] = source
		}
		if source.canonicalURL != "" {
			byURL[source.canonicalURL] = source
		}
	}

	var connections []SourceConnection
	seen := make(map[[2]int64]bool)
	for _, source := range sources {
		from := archiveConnectionLink(source)
		if from.URL == "" {
			continue
		}
		for _, link := range source.linkedURLs {
			target, ok := byURL[link]
			if !ok || source.id == target.id {
				continue
			}
			key := [2]int64{source.id, target.id}
			if seen[key] {
				continue
			}
			to := archiveConnectionLink(target)
			if to.URL == "" {
				continue
			}
			connections = append(connections, SourceConnection{From: from, To: to})
			seen[key] = true
		}
	}
	return connections
}

func archiveConnectionLink(source archiveSourceRow) StoryLink {
	href := feeds.SafeHTTPURL(source.url)
	title := strings.Join(strings.Fields(source.title), " ")
	if title == "" {
		title = href
	}
	return StoryLink{Title: title, URL: href}
}

var connectionMarkdownLabel = strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]", "<", "\\<", ">", "\\>")
var connectionMarkdownURL = strings.NewReplacer("\\", "%5C", "<", "%3C", ">", "%3E")

func connectionMarkdownLink(link StoryLink) string {
	return fmt.Sprintf("[%s](<%s>)", connectionMarkdownLabel.Replace(link.Title), connectionMarkdownURL.Replace(link.URL))
}
