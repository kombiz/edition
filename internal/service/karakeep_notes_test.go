package service_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/service"
)

const (
	karakeepBookmark   = `{"note":"My note","archived":true,"tags":[{"name":"Garden Plans","attachedBy":"human"},{"name":"grid-storage","attachedBy":"human"},{"name":"robots","attachedBy":"ai"}]}`
	karakeepHighlights = `{"highlights":[{"text":"Second","note":null,"startOffset":90},{"text":"First","note":"Why","startOffset":5}]}`
)

// newKarakeepNotes answers only the two reads, and fails the test on any write.
func newKarakeepNotes(t *testing.T, answers map[string]string) (*db.DB, *service.KarakeepNotesReader, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected request: %s", r.Method)
		}
		body, ok := answers[strings.TrimPrefix(r.URL.Path, "/api/v1/bookmarks/")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
		} else if body == "" {
			w.WriteHeader(http.StatusInternalServerError)
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	d := db.NewTestDB(t)
	return d, service.NewKarakeepNotesReader(d, srv.URL, "test-key"), srv.URL
}

func TestKarakeepNotesForAPage(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	d, reader, url := newKarakeepNotes(t, map[string]string{
		"page": karakeepBookmark, "page/highlights": karakeepHighlights,
	})
	list := insertFeed(t, ctx, d, url+"/api/v1/rss/lists/one?token=secret")
	other := insertFeed(t, ctx, d, "https://example.com/feed")
	add := func(feed int64, guid, canonical string) int64 {
		id := insertArticle(t, ctx, d, feed, articleSeed{guid: guid, publishedAt: time.Now()})
		execSeed(t, d, `UPDATE articles SET canonical_url = ? WHERE id = ?`, canonical, id)
		return id
	}
	shared := add(list, "page", "https://example.com/page")
	deleted := add(list, "deleted", "https://example.com/deleted")
	copied := add(other, "their-guid", "https://example.com/page")
	// Another feed can use any GUID, so it never counts as a bookmark ID.
	sameGUID := add(other, "page", "https://example.com/else")
	noAddress := add(other, "no-address", "")
	add(list, "page-without-address", "")

	want := service.KarakeepNotes{
		Note:       "My note",
		Tags:       []string{"Garden Plans", "grid-storage"},
		Highlights: []service.KarakeepHighlight{{Text: "First", Note: "Why"}, {Text: "Second"}},
	}
	none := service.KarakeepNotes{Tags: []string{}, Highlights: []service.KarakeepHighlight{}}
	check := func(name string, id int64, want service.KarakeepNotes) {
		t.Helper()
		got, err := reader.ForArticle(ctx, id)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %+v, %v, want %+v", name, got, err, want)
		}
	}
	check("shared page", shared, want)
	check("same page from another feed", copied, want)
	check("deleted in Karakeep", deleted, none)
	check("another feed's GUID", sameGUID, none)
	check("page without an address", noAddress, none)
	check("unknown article", 9999, none)

	// One feed with two entries at this address: it does not name one page.
	add(other, "entry-two", "https://example.com/page")
	check("address with several entries", copied, none)
	check("shared page itself", shared, want)
}

func TestKarakeepNotesLeaveOutEditionTags(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	d, reader, url := newKarakeepNotes(t, map[string]string{
		"page": `{"tags":[{"name":"edition-story","attachedBy":"human"},{"name":"old-topic-of-edition","attachedBy":"human"},
			{"name":"x","attachedBy":"human"},{"name":"To Read","attachedBy":"human"},{"name":"home/garden","attachedBy":"human"},{"name":"AI Tag","attachedBy":"ai"}]}`,
		"page/highlights": `{"highlights":[]}`,
	})
	list := insertFeed(t, ctx, d, url+"/api/v1/rss/lists/one")
	got, err := reader.ForArticle(ctx, insertArticle(t, ctx, d, list, articleSeed{guid: "page", publishedAt: time.Now()}))
	if want := []string{"To Read", "home/garden"}; err != nil || !reflect.DeepEqual(got.Tags, want) {
		t.Fatalf("tags = %q, %v, want %q", got.Tags, err, want)
	}
}

func TestKarakeepNotesFailure(t *testing.T) {
	for name, answers := range map[string]map[string]string{
		"bookmark":           {"page": ""},
		"highlights":         {"page": karakeepBookmark, "page/highlights": ""},
		"highlights missing": {"page": karakeepBookmark},
		"not JSON":           {"page": "<html>"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := testContext(t)
			defer cancel()
			d, reader, url := newKarakeepNotes(t, answers)
			list := insertFeed(t, ctx, d, url+"/api/v1/rss/lists/one")
			_, err := reader.ForArticle(ctx, insertArticle(t, ctx, d, list, articleSeed{guid: "page", publishedAt: time.Now()}))
			if !errors.Is(err, service.ErrUnavailable) {
				t.Fatalf("err = %v, want ErrUnavailable", err)
			}
			if strings.Contains(err.Error(), "page") || strings.Contains(err.Error(), url) {
				t.Errorf("error names the page or address: %v", err)
			}
		})
	}
}
