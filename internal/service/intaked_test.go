package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/obra/edition/internal/service"
)

// fakeIntaked records what arrives and answers with the next reply. The last
// reply repeats. A nil reply drops the connection after reading the request.
type fakeIntaked struct {
	*httptest.Server
	mu      sync.Mutex
	bodies  []map[string]any
	auth    []string
	replies []func(http.ResponseWriter)
}

func reply(status int, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func receipt(status string) func(http.ResponseWriter) {
	return reply(200, `{"success":true,"data":{"canonical_id":"edition:x","document_id":"doc-1","status":"`+status+`"}}`)
}

func newFakeIntaked(t *testing.T, replies ...func(http.ResponseWriter)) *fakeIntaked {
	t.Helper()
	f := &fakeIntaked{replies: replies}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/ingest" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("body: %v", err)
		}
		f.mu.Lock()
		f.bodies = append(f.bodies, body)
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		next := f.replies[min(len(f.bodies), len(f.replies))-1]
		f.mu.Unlock()
		if next == nil {
			panic(http.ErrAbortHandler)
		}
		next(w)
	}))
	t.Cleanup(f.Close)
	return f
}

// received returns the requests so far.
func (f *fakeIntaked) received() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.bodies)
}

func sendCopy(t *testing.T, s *service.IntakedSender, id int64) *service.StoryCopySend {
	t.Helper()
	got, err := s.Send(context.Background(), id)
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	return got
}

func TestIntakedSendsOnlyTheStory(t *testing.T) {
	d, copies, clusterID, full := copiesFixture(t)
	execSeed(t, d, `UPDATE articles SET is_saved = 1, source_meta = '{"note":"My private note"}', extracted_text = 'The pilot'||char(0)||' held 11% reserve overnight.' WHERE id = ?`, full)
	execSeed(t, d, `UPDATE social_posts SET quoted_author_handle = 'bob', quoted_text = 'Original point' WHERE remote_id = 'post-1'`)
	saved, _ := saveCopy(t, copies, "cluster", clusterID)
	execSeed(t, d, `UPDATE story_copies SET tags = '["my-private-tag","ai-tag"]' WHERE id = ?`, saved.ID)
	intaked := newFakeIntaked(t, receipt("created"))
	sender := service.NewIntakedSender(d, copies, intaked.URL, "test-key")

	if got, err := sender.Status(t.Context(), saved.ID); got != nil || err != nil {
		t.Fatalf("status before sending = %+v, %v", got, err)
	}
	got := sendCopy(t, sender, saved.ID)
	if got.Error != "" || got.URL != intaked.URL+"/flow/doc/doc-1" || got.PartlySearchable || got.UpdatedAt.IsZero() {
		t.Fatalf("result = %+v", got)
	}
	if intaked.auth[0] != "Bearer test-key" {
		t.Error("the key was not sent as a bearer token")
	}
	body := intaked.received()[0]
	for key := range body {
		if !strings.Contains(" source source_id title content_text content_type meta ", " "+key+" ") {
			t.Errorf("unexpected field %q left Edition", key)
		}
	}
	if body["source"] != "edition" || !strings.HasPrefix(body["source_id"].(string), "copy:cluster:") || body["title"] != "Battery pilot reports" {
		t.Errorf("identity = %v %v %v", body["source"], body["source_id"], body["title"])
	}
	raw, _ := json.Marshal(body)
	for _, private := range []string{"private", "ai-tag", `\u0000`} {
		if strings.Contains(string(raw), private) {
			t.Errorf("%q left Edition", private)
		}
	}
	// The summary and reactions come first, because search can miss the end.
	text, at := body["content_text"].(string), -1
	for _, want := range []string{
		"Edition wrote this overview.", "Reaction by @alice.example", "The second night was the hard part.", "Quoting @bob: Original point",
		"Pilot results", "https://example.com/full", "The pilot held 11% reserve overnight.", "Only the feed text.",
	} {
		next := strings.Index(text, want)
		if next <= at {
			t.Errorf("%q is missing or out of order in:\n%s", want, text)
		}
		at = next
	}

	// It arrived, so pressing again sends nothing. A later change to the story
	// does not touch it either.
	execSeed(t, d, `UPDATE articles SET extracted_text = 'Corrected report.' WHERE id = ?`, full)
	if again := sendCopy(t, sender, saved.ID); again.URL != got.URL || len(intaked.received()) != 1 {
		t.Errorf("second press = %+v after %d requests", again, len(intaked.received()))
	}
}

func TestIntakedAnswers(t *testing.T) {
	for name, tc := range map[string]struct {
		replies  []func(http.ResponseWriter)
		requests int
		problem  string
	}{
		"updated":            {[]func(http.ResponseWriter){receipt("updated")}, 1, ""},
		"duplicate":          {[]func(http.ResponseWriter){receipt("duplicate")}, 1, ""},
		"merged":             {[]func(http.ResponseWriter){receipt("merged")}, 1, ""},
		"key refused":        {[]func(http.ResponseWriter){reply(401, "")}, 1, "refused Edition’s key"},
		"not accepted":       {[]func(http.ResponseWriter){reply(422, "")}, 1, "didn’t accept this copy (HTTP 422)"},
		"recovers":           {[]func(http.ResponseWriter){reply(503, ""), receipt("created")}, 2, ""},
		"lost answer":        {[]func(http.ResponseWriter){nil, receipt("duplicate")}, 2, ""},
		"stays down":         {[]func(http.ResponseWriter){reply(503, "")}, 3, "had a problem (HTTP 503)"},
		"no answer":          {[]func(http.ResponseWriter){nil}, 3, "didn’t answer"},
		"not a receipt":      {[]func(http.ResponseWriter){reply(200, "<html>")}, 3, "didn’t confirm"},
		"reported a failure": {[]func(http.ResponseWriter){reply(200, `{"success":false,"data":{"document_id":"doc-1","status":"created"}}`)}, 3, "didn’t confirm"},
		"no document":        {[]func(http.ResponseWriter){reply(200, `{"success":true,"data":{"status":"created"}}`)}, 3, "didn’t confirm"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d, copies, clusterID, _ := copiesFixture(t)
			saved, _ := saveCopy(t, copies, "cluster", clusterID)
			intaked := newFakeIntaked(t, tc.replies...)
			sender := service.NewIntakedSender(d, copies, intaked.URL, "test-key")
			got := sendCopy(t, sender, saved.ID)
			if (tc.problem == "") != (got.Error == "") || !strings.Contains(got.Error, tc.problem) || (got.URL == "") != (got.Error != "") {
				t.Errorf("result = %+v, want problem %q", got, tc.problem)
			}
			if len(intaked.received()) != tc.requests {
				t.Errorf("requests = %d, want %d", len(intaked.received()), tc.requests)
			}
			requests := intaked.received()
			for _, body := range requests {
				if body["source_id"] != requests[0]["source_id"] {
					t.Error("a retry changed the document’s name")
				}
			}
			if tc.problem != "" {
				intaked.mu.Lock()
				intaked.replies = []func(http.ResponseWriter){receipt("created")}
				intaked.mu.Unlock()
				if again := sendCopy(t, sender, saved.ID); again.Error != "" || again.URL == "" {
					t.Errorf("trying again = %+v", again)
				}
			}
		})
	}
}

func TestIntakedKeepsTheKeyFromARedirect(t *testing.T) {
	d, copies, clusterID, _ := copiesFixture(t)
	saved, _ := saveCopy(t, copies, "cluster", clusterID)
	elsewhere := newFakeIntaked(t, receipt("created"))
	intaked := newFakeIntaked(t, func(w http.ResponseWriter) {
		w.Header().Set("Location", elsewhere.URL+"/ingest")
		w.WriteHeader(http.StatusTemporaryRedirect)
	})
	got := sendCopy(t, service.NewIntakedSender(d, copies, intaked.URL, "test-key"), saved.ID)
	if got.Error == "" || len(elsewhere.received()) != 0 {
		t.Errorf("result = %+v, redirected requests = %d", got, len(elsewhere.received()))
	}
}

func TestIntakedLongStories(t *testing.T) {
	d, copies, clusterID, full := copiesFixture(t)
	intaked := newFakeIntaked(t, receipt("created"))
	sender := service.NewIntakedSender(d, copies, intaked.URL, "test-key")
	execSeed(t, d, `UPDATE articles SET extracted_text = ? WHERE id = ?`, strings.Repeat("é", 260_000), full)
	long, _ := saveCopy(t, copies, "cluster", clusterID)
	if got := sendCopy(t, sender, long.ID); got.Error != "" || !got.PartlySearchable {
		t.Errorf("long story = %+v", got)
	}
	execSeed(t, d, `UPDATE articles SET extracted_text = ? WHERE id = ?`, strings.Repeat("x", 2<<20), full)
	huge, _ := saveCopy(t, copies, "cluster", clusterID)
	if got := sendCopy(t, sender, huge.ID); !strings.Contains(got.Error, "larger than intaked accepts") || len(intaked.received()) != 1 {
		t.Errorf("huge story = %+v after %d requests", got, len(intaked.received()))
	}
}

func TestIntakedMissingCopy(t *testing.T) {
	d, copies, clusterID, _ := copiesFixture(t)
	saved, _ := saveCopy(t, copies, "cluster", clusterID)
	intaked := newFakeIntaked(t, func(w http.ResponseWriter) {
		if err := copies.Delete(context.Background(), saved.ID); err != nil {
			t.Error(err)
		}
		receipt("created")(w)
	})
	sender := service.NewIntakedSender(d, copies, intaked.URL, "test-key")
	for _, id := range []int64{saved.ID, 999} { // Deleted on its way, and never there.
		if _, err := sender.Send(t.Context(), id); !errors.Is(err, service.ErrNotFound) {
			t.Errorf("Send(%d) = %v, want not found", id, err)
		}
	}
	if len(intaked.received()) != 1 {
		t.Errorf("requests = %d, want 1", len(intaked.received()))
	}
}

// Two windows send the same copy. The slow one fails after the other arrived.
func TestIntakedLateFailureKeepsSuccess(t *testing.T) {
	d, copies, clusterID, _ := copiesFixture(t)
	saved, _ := saveCopy(t, copies, "cluster", clusterID)
	started, release := make(chan struct{}), make(chan struct{})
	intaked := newFakeIntaked(t, func(w http.ResponseWriter) {
		close(started)
		<-release
		w.WriteHeader(http.StatusUnauthorized)
	}, receipt("created"))
	sender := service.NewIntakedSender(d, copies, intaked.URL, "test-key")
	slow := make(chan *service.StoryCopySend, 1)
	go func() {
		got, err := sender.Send(context.Background(), saved.ID)
		if err != nil {
			t.Error(err)
		}
		slow <- got
	}()
	<-started
	first := sendCopy(t, sender, saved.ID)
	close(release)
	if late := <-slow; first.Error != "" || late == nil || late.Error != "" || late.URL != first.URL {
		t.Errorf("first = %+v, late = %+v", first, late)
	}
}
