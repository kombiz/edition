package model

// OfflineLibrary identifies both the library and its current history.
type OfflineLibrary struct {
	LibraryID  string `json:"library_id"`
	Generation string `json:"generation"`
}

// OfflineItem is one feed or source. Each cluster member is a separate
// article so even a very large story can be split across pages.
type OfflineItem struct {
	Kind    string          `json:"kind"`
	ID      int64           `json:"id"`
	Status  string          `json:"status,omitempty"`
	Feed    *OfflineFeed    `json:"feed,omitempty"`
	Article *OfflineArticle `json:"article,omitempty"`
}

type OfflineFeed struct {
	Title       string `json:"title"`
	FeedKind    string `json:"feed_kind"`
	Category    string `json:"category"`
	Subscribed  bool   `json:"subscribed"`
	UnreadCount int64  `json:"unread_count"`
}

type OfflineArticle struct {
	Text           *string `json:"text,omitempty"`
	Title          string  `json:"title"`
	FeedID         int64   `json:"feed_id"`
	Subscribed     bool    `json:"subscribed"`
	PublishedAt    string  `json:"published_at"`
	IsRead         bool    `json:"is_read"`
	ReadRevision   int64   `json:"read_revision"`
	IsSaved        bool    `json:"is_saved"`
	SavedAt        string  `json:"saved_at,omitempty"`
	ContentVersion string  `json:"content_version"`
	BodyBytes      int64   `json:"body_bytes"`
	ClusterID      int64   `json:"cluster_id,omitempty"`
	Headline       string  `json:"headline,omitempty"`
}

type OfflinePage struct {
	OfflineLibrary
	Changes    []OfflineItem `json:"changes"`
	NextCursor string        `json:"next_cursor"`
	HasMore    bool          `json:"has_more"`
}

type OfflineText struct {
	OfflineLibrary
	ArticleID      int64  `json:"article_id"`
	ContentVersion string `json:"content_version"`
	Text           string `json:"text"`
	NextOffset     int64  `json:"next_offset"`
	HasMore        bool   `json:"has_more"`
}

type OfflineRead struct {
	ArticleID    int64  `json:"article_id"`
	ReadRevision *int64 `json:"read_revision"`
}

type OfflineResults struct {
	OfflineLibrary
	Results []OfflineItem `json:"results"`
}

type PaperCredit struct {
	Outlet string `json:"outlet"`
	Title  string `json:"title"`
}

type OfflineImageRef struct {
	ArticleID int64  `json:"article_id"`
	Version   string `json:"version"`
}

// OfflineImage stores one bit per pixel in byte-aligned rows. The first
// pixel uses the high bit. Set bits are black. JSON encodes Bits as base64.
type OfflineImage struct {
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Bits    []byte `json:"bits"`
	Version string `json:"version"`
}

type PaperSection struct {
	Image   *OfflineImageRef `json:"image,omitempty"`
	TopicID int64            `json:"topic_id,omitempty"`
	Unread  int              `json:"unread_count,omitempty"`
	Dimmed  bool             `json:"is_dimmed,omitempty"`
	Topic   string           `json:"topic,omitempty"`
	Credits []PaperCredit    `json:"credits,omitempty"`
	Kind    string           `json:"kind"`
	Title   string           `json:"title"`
	Text    string           `json:"text"`
	Count   int              `json:"count"`
	Sources []int64          `json:"sources,omitempty"`
}

type OfflinePaper struct {
	OfflineLibrary
	Date     string         `json:"date"`
	Sections []PaperSection `json:"sections"`
}

type OfflineTopic struct {
	OfflineLibrary
	TopicID    int64          `json:"topic_id"`
	Sections   []PaperSection `json:"sections"`
	NextCursor string         `json:"next_cursor,omitempty"`
}

type OfflineTopicResult struct {
	TopicID int64         `json:"topic_id"`
	Version string        `json:"version"`
	Page    *OfflineTopic `json:"page,omitempty"`
}

type OfflineTopics struct {
	OfflineLibrary
	Results []OfflineTopicResult `json:"results"`
}
