package service

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"

	"github.com/obra/edition/internal/feeds"
	"github.com/obra/edition/internal/model"
)

func offlineLeadImage(item model.StreamItem) *model.OfflineImageRef {
	if item.Kind == "article" {
		return offlineImageRef(item.ID, item.ImageURL)
	}
	for _, member := range item.Articles {
		if ref := offlineImageRef(member.ID, member.ImageURL); ref != nil {
			return ref
		}
	}
	return nil
}

// The cache key identifies the selected URL and rendering recipe. Listing a
// page never contacts an image host. Change the recipe key with the renderer.
func offlineImageRef(id int64, raw string) *model.OfflineImageRef {
	if id <= 0 || raw == "" || len(raw) > feeds.MaxIndexedURLLength {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil
	}
	sum := sha256.Sum256([]byte("576x288-gray-floyd-steinberg-v1\x00" + raw))
	return &model.OfflineImageRef{ArticleID: id, Version: hex.EncodeToString(sum[:16])}
}
