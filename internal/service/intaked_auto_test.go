package service_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/service"
)

// autoIntaked stores documents by source_id, so a second one for a story shows.
type autoIntaked struct {
	*httptest.Server
	mu     sync.Mutex
	docs   map[string]string
	posts  int
	status int           // Answers every request when set.
	hold   chan struct{} // A POST signals arrived, then waits for hold.
	came   chan struct{}
}

func newAutoIntaked(t *testing.T) *autoIntaked {
	t.Helper()
	f := &autoIntaked{docs: map[string]string{}, came: make(chan struct{}, 10)}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		status, hold := f.status, f.hold
		if r.Method == http.MethodPost {
			f.posts++
		}
		f.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		if r.Method == http.MethodDelete {
			f.mu.Lock()
			delete(f.docs, strings.TrimPrefix(r.URL.Path, "/documents/edition/"))
			f.mu.Unlock()
			_, _ = io.WriteString(w, `{"success":true,"data":{"status":"deleted"}}`)
			return
		}
		if hold != nil {
			f.came <- struct{}{}
			<-hold
		}
		var body struct {
			SourceID string `json:"source_id"`
		}
		_ = json.Unmarshal(raw, &body)
		f.mu.Lock()
		f.docs[body.SourceID] = string(raw)
		f.mu.Unlock()
		receipt("created")(w)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *autoIntaked) set(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = status
}

// want checks how many sends arrived and how many documents intaked holds.
func (f *autoIntaked) want(t *testing.T, step string, posts, docs int) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.posts != posts || len(f.docs) != docs {
		t.Fatalf("%s: %d sends and %d documents, want %d and %d", step, f.posts, len(f.docs), posts, docs)
	}
}

func track(t *testing.T, d *db.DB, kind string, id int64) {
	t.Helper()
	execSeed(t, d, `INSERT INTO tracked_stories (kind, target_id) VALUES (?, ?)`, kind, id)
}

func turnOn(t *testing.T, s *service.IntakedSender) {
	t.Helper()
	if err := s.SetAutoSend(t.Context(), true); err != nil {
		t.Fatal(err)
	}
}

func pass(t *testing.T, s *service.IntakedSender) {
	t.Helper()
	if err := s.SendTracked(t.Context()); err != nil {
		t.Fatalf("SendTracked: %v", err)
	}
}

// later moves every remembered time back by hours.
func later(t *testing.T, d *db.DB, hours int) {
	t.Helper()
	at := db.FormatTime(time.Now().UTC().Add(-time.Duration(hours) * time.Hour))
	execSeed(t, d, `UPDATE story_intaked_documents SET updated_at = ?`, at)
	execSeed(t, d, `UPDATE story_intaked_auto_sends SET retry_at = ? WHERE retry_at IS NOT NULL`, at)
}

func TestIntakedAutoSendFollowsTheStory(t *testing.T) {
	d, copies, clusterID, full := copiesFixture(t)
	intaked := newAutoIntaked(t)
	sender := service.NewIntakedSender(d, copies, intaked.URL, "test-key")

	track(t, d, "cluster", clusterID)
	pass(t, sender)
	intaked.want(t, "off by default", 0, 0)
	turnOn(t, sender)
	pass(t, sender)
	intaked.want(t, "first pass", 1, 1)
	if list, err := copies.List(t.Context(), "", ""); err != nil || len(list) != 0 {
		t.Fatalf("Saved has %d copies, %v", len(list), err)
	}

	later(t, d, 7)
	execSeed(t, d, `UPDATE social_posts SET like_count = like_count + 50`)
	execSeed(t, d, `UPDATE story_clusters SET overview_md = 'A new summary.'`)
	pass(t, sender)
	intaked.want(t, "likes and summary only", 1, 1)

	later(t, d, 5)
	execSeed(t, d, `UPDATE articles SET extracted_text = 'Corrected report.' WHERE id = ?`, full)
	pass(t, sender)
	intaked.want(t, "changed within 6 hours", 1, 1)
	later(t, d, 7)
	pass(t, sender)
	intaked.want(t, "changed source", 2, 1)

	later(t, d, 7)
	seedReaction(t, d, "bob.example", full, "post-9", "A new reaction.", time.Now().UTC(), false)
	execSeed(t, d, `DELETE FROM tracked_stories`)
	pass(t, sender)
	intaked.want(t, "untracked", 2, 1)
	track(t, d, "cluster", clusterID)
	if err := sender.SetAutoSend(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	pass(t, sender)
	intaked.want(t, "turned off", 2, 1)
	turnOn(t, sender)
	pass(t, sender)
	intaked.want(t, "new reaction", 3, 1)
}

func TestIntakedAutoSendKeepsPrivateThingsOut(t *testing.T) {
	d, copies, clusterID, full := copiesFixture(t)
	execSeed(t, d, `UPDATE feeds SET title = 'Bookmarks from My secret list', url = 'https://keep.example/api/v1/rss/lists/abc?token=hidden' WHERE id = (SELECT feed_id FROM articles WHERE id = ?)`, full)
	execSeed(t, d, `UPDATE articles SET is_saved = 1, source_meta = '{"note":"My secret note"}' WHERE id = ?`, full)
	execSeed(t, d, `INSERT INTO personal_tags (article_id, tag, created_at) VALUES (?, 'secret-tag', ?)`, full, db.Now())
	intaked := newAutoIntaked(t)
	sender := service.NewIntakedSender(d, copies, intaked.URL, "test-key")
	track(t, d, "cluster", clusterID)
	turnOn(t, sender)
	pass(t, sender)
	intaked.want(t, "sent", 1, 1)
	for _, body := range intaked.docs {
		if strings.Contains(body, "secret") || strings.Contains(body, "hidden") {
			t.Errorf("something private left Edition: %s", body)
		}
		if !strings.Contains(body, `"publisher":"example.com"`) {
			t.Errorf("the source does not name its site: %s", body)
		}
	}
}

func TestIntakedAutoSendUsesTheDocumentSentByHand(t *testing.T) {
	d, copies, clusterID, full := copiesFixture(t)
	intaked := newAutoIntaked(t)
	sender := service.NewIntakedSender(d, copies, intaked.URL, "test-key")
	saved, _ := saveCopy(t, copies, "cluster", clusterID)
	sendCopy(t, sender, saved.ID)
	// Documents sent before migration 915 have another source_id.
	execSeed(t, d, `UPDATE story_intaked_documents SET source_id = 'copy:legacy'`)
	intaked.docs = map[string]string{"copy:legacy": ""}
	track(t, d, "cluster", clusterID)
	turnOn(t, sender)
	later(t, d, 7)
	pass(t, sender)
	intaked.want(t, "unchanged since the copy", 1, 1)

	execSeed(t, d, `UPDATE articles SET extracted_text = 'Corrected report.' WHERE id = ?`, full)
	pass(t, sender)
	intaked.want(t, "changed since the copy", 2, 1)
	if !strings.Contains(intaked.docs["copy:legacy"], "Corrected report.") {
		t.Error("the document sent by hand was not updated")
	}
	if got, err := sender.Status(t.Context(), saved.ID); err != nil || got == nil || got.URL == "" || got.NewerInIntaked {
		t.Errorf("the saved copy can no longer remove the document: %+v, %v", got, err)
	}
}

func TestIntakedRemovalStopsAutoSendForGood(t *testing.T) {
	d, copies, clusterID, full := copiesFixture(t)
	intaked := newAutoIntaked(t)
	sender := service.NewIntakedSender(d, copies, intaked.URL, "test-key")
	track(t, d, "cluster", clusterID)
	turnOn(t, sender)
	pass(t, sender)
	saved, _ := saveCopy(t, copies, "cluster", clusterID)

	// Asking is enough, even while intaked refuses.
	intaked.set(http.StatusUnauthorized)
	if got, err := sender.Remove(t.Context(), saved.ID); err != nil || got.Error == "" {
		t.Fatalf("refused remove = %+v, %v", got, err)
	}
	intaked.set(0)
	later(t, d, 7)
	execSeed(t, d, `UPDATE articles SET extracted_text = 'Corrected report.' WHERE id = ?`, full)
	pass(t, sender)
	intaked.want(t, "after a refused removal", 1, 1)
	if got, err := sender.Remove(t.Context(), saved.ID); err != nil || got.Error != "" || got.Sent != nil {
		t.Fatalf("remove = %+v, %v", got, err)
	}
	execSeed(t, d, `DELETE FROM tracked_stories`)
	track(t, d, "cluster", clusterID)
	pass(t, sender)
	intaked.want(t, "tracked again after removal", 1, 0)

	// The reader can still send it, and that does not start automatic sends.
	sendCopy(t, sender, saved.ID)
	later(t, d, 7)
	pass(t, sender)
	intaked.want(t, "sent by hand after removal", 2, 1)
}

// The reader removes a story while an automatic update is on its way.
func TestIntakedRemovalWaitsForAutoSend(t *testing.T) {
	d, copies, clusterID, full := copiesFixture(t)
	intaked := newAutoIntaked(t)
	sender := service.NewIntakedSender(d, copies, intaked.URL, "test-key")
	track(t, d, "cluster", clusterID)
	turnOn(t, sender)
	pass(t, sender)
	saved, _ := saveCopy(t, copies, "cluster", clusterID)
	later(t, d, 7)
	execSeed(t, d, `UPDATE articles SET extracted_text = 'Corrected report.' WHERE id = ?`, full)

	hold := make(chan struct{})
	intaked.mu.Lock()
	intaked.hold = hold
	intaked.mu.Unlock()
	sent, removed := make(chan error, 1), make(chan error, 1)
	go func() { sent <- sender.SendTracked(t.Context()) }()
	<-intaked.came
	go func() {
		_, err := sender.Remove(t.Context(), saved.ID)
		removed <- err
	}()
	time.Sleep(50 * time.Millisecond) // Let the removal reach the lock.
	close(hold)
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	if err := <-removed; err != nil {
		t.Fatal(err)
	}
	intaked.want(t, "removed during an update", 2, 0)
}

func TestIntakedAutoSendRetriesLater(t *testing.T) {
	d, copies, clusterID, full := copiesFixture(t)
	intaked := newAutoIntaked(t)
	sender := service.NewIntakedSender(d, copies, intaked.URL, "test-key")
	track(t, d, "cluster", clusterID)
	execSeed(t, d, `INSERT INTO tracked_stories (kind, target_id, created_at) VALUES ('article', ?, '2099-01-01T00:00:00.000000000Z')`, full)
	turnOn(t, sender)
	intaked.set(http.StatusUnprocessableEntity)
	err := sender.SendTracked(t.Context())
	if err == nil || strings.Contains(err.Error(), "Battery") || strings.Contains(err.Error(), "example.com") {
		t.Fatalf("error = %v, want one that names no story", err)
	}
	intaked.want(t, "refused", 1, 0)

	// The next pass skips the story that failed and sends the other one.
	intaked.set(0)
	pass(t, sender)
	intaked.want(t, "other story", 2, 1)
	pass(t, sender)
	intaked.want(t, "still waiting", 2, 1)
	execSeed(t, d, `UPDATE story_intaked_auto_sends SET retry_at = ?`, db.Now())
	pass(t, sender)
	intaked.want(t, "retried", 3, 2)
}
