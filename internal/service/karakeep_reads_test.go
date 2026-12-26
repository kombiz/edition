package service_test

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

// fakeKarakeep keeps the archived mark of each bookmark. fail, when set, may
// answer a request itself by returning true.
type fakeKarakeep struct {
	*httptest.Server
	mu       sync.Mutex
	archived map[string]bool
	patches  int
	fail     func(w http.ResponseWriter, r *http.Request) bool
}

func newFakeKarakeep(t *testing.T, archived map[string]bool) *fakeKarakeep {
	t.Helper()
	f := &fakeKarakeep{archived: archived}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("missing Karakeep authorization")
		}
		if f.fail != nil && f.fail(w, r) {
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/v1/bookmarks/")
		if _, ok := f.archived[id]; !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method == http.MethodPatch {
			var body map[string]bool
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 1 {
				t.Errorf("patch body = %v, %v", body, err)
			}
			f.archived[id] = body["archived"]
			f.patches++
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "archived": f.archived[id]})
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeKarakeep) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *fakeKarakeep) want(t *testing.T, step string, want map[string]bool, patches int) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !maps.Equal(f.archived, want) || f.patches != patches {
		t.Fatalf("%s: archived = %v after %d changes, want %v after %d", step, f.archived, f.patches, want, patches)
	}
}

type karakeepReads struct {
	*fakeKarakeep
	ctx       context.Context
	db        *db.DB
	mutations *service.MutationService
	archiver  *service.KarakeepReadArchiver
	feed      int64
}

func newKarakeepReads(t *testing.T, archived map[string]bool) karakeepReads {
	t.Helper()
	ctx, cancel := testContext(t)
	t.Cleanup(cancel)
	d := db.NewTestDB(t)
	fake := newFakeKarakeep(t, archived)
	return karakeepReads{
		fakeKarakeep: fake, ctx: ctx, db: d,
		mutations: service.NewMutationService(d, nil),
		archiver:  service.NewKarakeepReadArchiver(d, fake.URL, "test-key"),
		feed:      insertFeed(t, ctx, d, fake.URL+"/api/v1/rss/lists/one?token=secret"),
	}
}

func (k karakeepReads) page(t *testing.T, feed int64, guid string) int64 {
	t.Helper()
	return insertArticle(t, k.ctx, k.db, feed, articleSeed{guid: guid, publishedAt: time.Now().Add(-time.Hour)})
}

func (k karakeepReads) read(t *testing.T, id int64, isRead bool) {
	t.Helper()
	if err := k.mutations.SetArticleRead(k.ctx, id, isRead); err != nil {
		t.Fatal(err)
	}
}

func (k karakeepReads) sync(t *testing.T) {
	t.Helper()
	if err := k.archiver.Sync(k.ctx); err != nil {
		t.Fatal(err)
	}
}

func TestKarakeepReadsArchiveOnlyPagesTheReaderRead(t *testing.T) {
	k := newKarakeepReads(t, map[string]bool{"read": false, "cleared": false, "other": false})
	read := k.page(t, k.feed, "read")
	k.page(t, k.feed, "cleared")
	// Another feed can use any GUID, so only Karakeep's own lists count.
	other := k.page(t, insertFeed(t, k.ctx, k.db, "https://example.com/feed"), "other")
	k.read(t, read, true)
	k.read(t, other, true)
	if _, err := k.mutations.MarkStreamReadAll(k.ctx, "all", 0); err != nil {
		t.Fatal(err)
	}
	k.sync(t)
	k.want(t, "read", map[string]bool{"read": true, "cleared": false, "other": false}, 1)

	// Taking it out of the archive in Karakeep is the reader's choice.
	k.set(func() { k.archived["read"] = false })
	k.sync(t)
	k.want(t, "unarchived in Karakeep", map[string]bool{"read": false, "cleared": false, "other": false}, 1)
}

func TestKarakeepReadsFromConnectedReaders(t *testing.T) {
	k := newKarakeepReads(t, map[string]bool{"one": false, "list1": false, "list2": false, "offline": false})
	one, offline := k.page(t, k.feed, "one"), k.page(t, k.feed, "offline")
	list := []int64{k.page(t, k.feed, "list1"), k.page(t, k.feed, "list2")}
	mark := func(ids []int64, isRead bool) {
		t.Helper()
		if err := k.mutations.SetReaderState(k.ctx, ids, "read", isRead); err != nil {
			t.Fatal(err)
		}
	}
	mark([]int64{one}, true)
	mark(list, true)
	var library model.OfflineLibrary
	if err := k.db.QueryRow(k.ctx, `SELECT library_id, generation FROM offline_library`).Scan(&library.LibraryID, &library.Generation); err != nil {
		t.Fatal(err)
	}
	if _, err := k.mutations.OfflineRead(k.ctx, library, []model.OfflineRead{{ArticleID: offline, ReadRevision: new(int64)}}); err != nil {
		t.Fatal(err)
	}
	k.sync(t)
	k.want(t, "read", map[string]bool{"one": true, "list1": false, "list2": false, "offline": true}, 2)

	mark([]int64{one, offline}, false)
	k.sync(t)
	k.want(t, "unread", map[string]bool{"one": false, "list1": false, "list2": false, "offline": false}, 4)
}

func TestKarakeepReadsUndoOnlyWhatEditionArchived(t *testing.T) {
	k := newKarakeepReads(t, map[string]bool{"ours": false, "theirs": true})
	ours, theirs, gone := k.page(t, k.feed, "ours"), k.page(t, k.feed, "theirs"), k.page(t, k.feed, "gone")
	for _, id := range []int64{ours, theirs, gone} {
		k.read(t, id, true)
	}
	k.sync(t)
	k.want(t, "read", map[string]bool{"ours": true, "theirs": true}, 1)
	for _, id := range []int64{ours, theirs, gone} {
		k.read(t, id, false)
	}
	k.sync(t)
	k.sync(t)
	k.want(t, "unread", map[string]bool{"ours": false, "theirs": true}, 2)
	k.read(t, ours, true)
	k.sync(t)
	k.want(t, "read again", map[string]bool{"ours": true, "theirs": true}, 3)

	// Cleanup deletes the article. A fresh copy from the feed is not an unread.
	execSeed(t, k.db, `DELETE FROM articles WHERE id = ?`, ours)
	k.page(t, k.feed, "ours")
	k.sync(t)
	k.want(t, "cleaned up", map[string]bool{"ours": true, "theirs": true}, 3)
}

func TestKarakeepReadsPageInTwoLists(t *testing.T) {
	k := newKarakeepReads(t, map[string]bool{"page": false})
	first := k.page(t, k.feed, "page")
	second := k.page(t, insertFeed(t, k.ctx, k.db, k.URL+"/api/v1/rss/lists/two"), "page")
	k.read(t, first, true)
	k.sync(t)
	k.want(t, "one copy read", map[string]bool{"page": true}, 1)
	k.read(t, second, true)
	k.read(t, first, false)
	k.sync(t)
	k.want(t, "one copy still read", map[string]bool{"page": true}, 1)
	k.read(t, second, false)
	k.sync(t)
	k.want(t, "both unread", map[string]bool{"page": false}, 2)
}

func TestKarakeepReadsTryAgain(t *testing.T) {
	lostReply := func(k karakeepReads) func(http.ResponseWriter, *http.Request) bool {
		return func(_ http.ResponseWriter, r *http.Request) bool {
			if r.Method != http.MethodPatch {
				return false
			}
			k.archived["page"] = true
			panic(http.ErrAbortHandler)
		}
	}
	answer := func(method string, status int) func(karakeepReads) func(http.ResponseWriter, *http.Request) bool {
		return func(karakeepReads) func(http.ResponseWriter, *http.Request) bool {
			return func(w http.ResponseWriter, r *http.Request) bool {
				if r.Method != method {
					return false
				}
				w.WriteHeader(status)
				return true
			}
		}
	}
	for _, tc := range []struct {
		name string
		fail func(karakeepReads) func(http.ResponseWriter, *http.Request) bool
		// byReader: the reader archives the page in Karakeep before the retry.
		byReader bool
		// archived is what the page should be after it is marked unread.
		archived bool
	}{
		{"down", answer(http.MethodGet, 503), false, false},
		{"error on change", answer(http.MethodPatch, 500), false, false},
		{"reply lost", lostReply, false, false},
		{"refused, then archived by the reader", answer(http.MethodPatch, 401), true, true},
		{"unavailable, then archived by the reader", answer(http.MethodPatch, 503), true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newKarakeepReads(t, map[string]bool{"page": false})
			id := k.page(t, k.feed, "page")
			k.set(func() { k.fail = tc.fail(k) })
			k.read(t, id, true)
			err := k.archiver.Sync(k.ctx)
			if err == nil {
				t.Fatal("Sync reported no error")
			}
			if strings.Contains(err.Error(), "page") || strings.Contains(err.Error(), k.URL) {
				t.Errorf("error names the page or address: %v", err)
			}
			k.set(func() {
				k.fail = nil
				if tc.byReader {
					k.archived["page"] = true
				}
			})
			k.sync(t)
			k.set(func() {
				if !k.archived["page"] {
					t.Error("not archived after the retry")
				}
			})
			k.read(t, id, false)
			k.sync(t)
			k.set(func() {
				if k.archived["page"] != tc.archived {
					t.Errorf("archived after unread = %v, want %v", k.archived["page"], tc.archived)
				}
			})
		})
	}
}

func TestKarakeepReadsOneFailureDoesNotStopTheRest(t *testing.T) {
	k := newKarakeepReads(t, map[string]bool{"a": false, "b": false})
	k.read(t, k.page(t, k.feed, "a"), true)
	k.read(t, k.page(t, k.feed, "b"), true)
	k.fail = func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/a") {
			return false
		}
		w.WriteHeader(http.StatusInternalServerError)
		return true
	}
	if err := k.archiver.Sync(k.ctx); err == nil {
		t.Fatal("Sync reported no error")
	}
	k.want(t, "one failed", map[string]bool{"a": false, "b": true}, 1)
}
