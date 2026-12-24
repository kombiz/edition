package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/obra/edition/internal/db"
)

const karakeepNotesTimeout = 10 * time.Second

// KarakeepNotes is what the reader wrote and marked on one page in Karakeep.
type KarakeepNotes struct {
	Note       string              `json:"note"`
	Tags       []string            `json:"tags"`
	Highlights []KarakeepHighlight `json:"highlights"`
}

type KarakeepHighlight struct {
	Text string `json:"text"`
	Note string `json:"note"`
}

type karakeepTag struct {
	Name       string `json:"name"`
	AttachedBy string `json:"attachedBy"`
}

// KarakeepNotesReader asks Karakeep for a page's notes when the reader opens
// it. It only reads, and nothing it returns is stored in Edition.
type KarakeepNotesReader struct {
	db         *db.DB
	karakeep   KarakeepExporter
	feedPrefix string
}

func NewKarakeepNotesReader(d *db.DB, endpoint, apiKey string) *KarakeepNotesReader {
	return &KarakeepNotesReader{
		db:         d,
		karakeep:   newKarakeepExporter(endpoint, apiKey, ""),
		feedPrefix: endpoint + karakeepListFeedPath,
	}
}

// ForArticle returns empty notes for a page that is not in Karakeep, and
// ErrUnavailable when Karakeep fails. Neither the error nor the log names the
// page.
func (s *KarakeepNotesReader) ForArticle(ctx context.Context, articleID int64) (KarakeepNotes, error) {
	bookmarkID, err := s.bookmarkID(ctx, articleID)
	if err != nil {
		return KarakeepNotes{}, fmt.Errorf("find Karakeep bookmark: %w", err)
	}
	notes := KarakeepNotes{Tags: []string{}, Highlights: []KarakeepHighlight{}}
	if bookmarkID == "" {
		return notes, nil
	}
	if err := s.load(ctx, bookmarkID, &notes); err != nil {
		if ctx.Err() == nil {
			slog.Warn("Karakeep notes could not be loaded", "error", err)
		}
		return KarakeepNotes{}, fmt.Errorf("%w: Karakeep: %w", ErrUnavailable, err)
	}
	return notes, nil
}

// bookmarkID finds the page in the Karakeep lists the reader follows: the
// article itself, or a copy of it from another feed. As in story matching, an
// address that one feed uses for several entries does not identify a page.
func (s *KarakeepNotesReader) bookmarkID(ctx context.Context, articleID int64) (string, error) {
	var id string
	err := s.db.QueryRow(ctx, `
		SELECT shared.guid
		FROM articles a
		JOIN articles shared ON shared.id = a.id
			OR (a.canonical_url <> '' AND shared.canonical_url = a.canonical_url AND NOT EXISTS (
				SELECT 1 FROM articles entry
				WHERE entry.canonical_url = a.canonical_url
				GROUP BY +entry.feed_id HAVING COUNT(*) > 1
			))
		JOIN feeds f ON f.id = shared.feed_id AND substr(f.url, 1, length(?1)) = ?1
		WHERE a.id = ?2
		ORDER BY shared.id <> a.id, shared.id DESC
		LIMIT 1`, s.feedPrefix, articleID).Scan(&id)
	if errors.Is(err, db.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func (s *KarakeepNotesReader) load(ctx context.Context, bookmarkID string, notes *KarakeepNotes) error {
	ctx, cancel := context.WithTimeout(ctx, karakeepNotesTimeout)
	defer cancel()

	var bookmark struct {
		Note string        `json:"note"`
		Tags []karakeepTag `json:"tags"`
	}
	path := bookmarkPath(bookmarkID)
	status, err := s.karakeep.request(ctx, http.MethodGet, path+"?includeContent=false", nil, &bookmark)
	if status == http.StatusNotFound {
		return nil // The reader deleted it in Karakeep.
	}
	if err != nil {
		return fmt.Errorf("read bookmark: %w", err)
	}

	type placedHighlight struct {
		KarakeepHighlight
		StartOffset int `json:"startOffset"`
	}
	var marked struct {
		Highlights []placedHighlight `json:"highlights"`
	}
	if _, err := s.karakeep.request(ctx, http.MethodGet, path+"/highlights", nil, &marked); err != nil {
		return fmt.Errorf("read highlights: %w", err)
	}

	notes.Note = bookmark.Note
	notes.Tags = append(notes.Tags, readerKarakeepTags(bookmark.Tags)...)
	// Karakeep sends the newest first. Show them in the order of the page.
	slices.SortStableFunc(marked.Highlights, func(a, b placedHighlight) int {
		return cmp.Compare(a.StartOffset, b.StartOffset)
	})
	for _, highlight := range marked.Highlights {
		notes.Highlights = append(notes.Highlights, highlight.KarakeepHighlight)
	}
	return nil
}

// readerKarakeepTags keeps the tags the reader added. Karakeep records its own
// AI tags as "ai", but tags Edition adds to pages of followed stories look like
// the reader's. Edition marks each of those pages with karakeepStoryTag. Its
// older tags are not on record, so on a marked page every tag that Edition
// could have written is left out, even if the reader added the same one.
func readerKarakeepTags(tags []karakeepTag) []string {
	marked := slices.ContainsFunc(tags, func(tag karakeepTag) bool { return tag.Name == karakeepStoryTag })
	var names []string
	for _, tag := range tags {
		if tag.AttachedBy == "human" && !(marked && isEditionExportTag(tag.Name)) {
			names = append(names, tag.Name)
		}
	}
	return names
}

// isEditionExportTag reports whether exportTags could produce name.
func isEditionExportTag(name string) bool {
	return name == slugifyArchiveTitle(name) || slices.Equal(normalizeAITags([]string{name}), []string{name})
}
