package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	if body["source"] != "edition" || body["source_id"] != fmt.Sprintf("copy:cluster:%d", clusterID) || body["title"] != "Battery pilot reports" {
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

	// Sending the same copy again re-delivers under the same source_id and
	// still sends the frozen copy, not live edits.
	execSeed(t, d, `UPDATE articles SET extracted_text = 'Corrected report.' WHERE id = ?`, full)
	if again := sendCopy(t, sender, saved.ID); again.URL != got.URL || again.OlderInIntaked || again.NewerInIntaked || len(intaked.received()) != 2 {
		t.Errorf("second press = %+v after %d requests", again, len(intaked.received()))
	}
	if intaked.received()[1]["source_id"] != body["source_id"] || strings.Contains(intaked.received()[1]["content_text"].(string), "Corrected report.") {
		t.Errorf("re-sent body changed identity or read live text: %v", intaked.received()[1])
	}
}

func TestIntakedUpdatesExistingDocument(t *testing.T) {
	d, copies, clusterID, full := copiesFixture(t)
	first, _ := saveCopy(t, copies, "cluster", clusterID)
	intaked := newFakeIntaked(t, receipt("created"), receipt("updated"))
	sender := service.NewIntakedSender(d, copies, intaked.URL, "test-key")

	sent1 := sendCopy(t, sender, first.ID)
	if sent1.Error != "" || sent1.OlderInIntaked || sent1.NewerInIntaked || sent1.URL != intaked.URL+"/flow/doc/doc-1" {
		t.Fatalf("first send = %+v", sent1)
	}

	// Update the story with new text, a private note and a personal tag, then save v2.
	execSeed(t, d, `UPDATE articles SET is_saved = 1, source_meta = '{"note":"Updated private note"}', extracted_text = 'Corrected overnight reserve is 14%.' WHERE id = ?`, full)
	second, created := saveCopy(t, copies, "cluster", clusterID)
	if !created || second.Version != 2 {
		t.Fatalf("second copy = %+v created=%v", second, created)
	}
	execSeed(t, d, `UPDATE story_copies SET tags = '["my-private-tag","ai-tag"]' WHERE id = ?`, second.ID)

	// Before sending v2, v2 sees that an older copy of the story is in intaked.
	status2, err := sender.Status(t.Context(), second.ID)
	if err != nil || status2 == nil || !status2.OlderInIntaked || status2.NewerInIntaked || status2.Error != "" || status2.URL != sent1.URL {
		t.Fatalf("status of v2 before update = %+v, %v", status2, err)
	}

	// Sending v2 replaces the existing document using the exact same source_id,
	// without sending notes or tags.
	sent2 := sendCopy(t, sender, second.ID)
	if sent2.Error != "" || sent2.OlderInIntaked || sent2.NewerInIntaked || sent2.URL != sent1.URL {
		t.Fatalf("update result = %+v", sent2)
	}
	reqs := intaked.received()
	if len(reqs) != 2 || reqs[1]["source_id"] != reqs[0]["source_id"] {
		t.Fatalf("source_ids = %v vs %v", reqs[0]["source_id"], reqs[1]["source_id"])
	}
	raw, _ := json.Marshal(reqs[1])
	if !strings.Contains(string(raw), "Corrected overnight reserve is 14%.") {
		t.Errorf("updated text missing: %s", raw)
	}
	for _, private := range []string{"private", "ai-tag"} {
		if strings.Contains(string(raw), private) {
			t.Errorf("%q left Edition on update", private)
		}
	}

	// Now v1 sees that a newer copy (v2) is in intaked, and sending v1 refuses
	// to overwrite the newer document (even if v2 is later deleted).
	status1, err := sender.Status(t.Context(), first.ID)
	if err != nil || status1 == nil || status1.OlderInIntaked || !status1.NewerInIntaked || status1.URL != sent1.URL {
		t.Fatalf("status of v1 after v2 update = %+v, %v", status1, err)
	}
	if kept := sendCopy(t, sender, first.ID); kept.Error != "" || !kept.NewerInIntaked || kept.URL != sent1.URL || len(intaked.received()) != 2 {
		t.Fatalf("sending older v1 = %+v after %d requests, want no downgrade", kept, len(intaked.received()))
	}
	if err := copies.Delete(t.Context(), second.ID); err != nil {
		t.Fatal(err)
	}
	if kept := sendCopy(t, sender, first.ID); !kept.NewerInIntaked || len(intaked.received()) != 2 {
		t.Fatalf("sending older v1 after deleting v2 = %+v after %d requests", kept, len(intaked.received()))
	}
}

// Documents sent before this change had a hash suffix in source_id. Updating
// them with a newer copy (even after the old copy is deleted) must reuse that
// original source_id so intaked replaces the old document instead of making a
// second one.
func TestIntakedUpdatesPreChangeDocument(t *testing.T) {
	d, copies, clusterID, full := copiesFixture(t)
	first, _ := saveCopy(t, copies, "cluster", clusterID)
	var oldHash string
	if err := d.QueryRow(t.Context(), `SELECT evidence_hash FROM story_copies WHERE id = ?`, first.ID).Scan(&oldHash); err != nil {
		t.Fatal(err)
	}
	legacySourceID := fmt.Sprintf("copy:cluster:%d:%s", clusterID, oldHash[:16])
	execSeed(t, d, `INSERT INTO story_intaked_documents (kind, target_id, source_id, document_id, copy_id, partly_searchable, updated_at)
		VALUES ('cluster', ?, ?, 'legacy-doc', ?, 0, '2026-12-22T10:00:00.000000000Z')`, clusterID, legacySourceID, first.ID)

	// Delete the old copy to verify the story's intaked link survives copy deletes.
	if err := copies.Delete(t.Context(), first.ID); err != nil {
		t.Fatal(err)
	}
	execSeed(t, d, `UPDATE articles SET extracted_text = 'Newer text after deleting v1.' WHERE id = ?`, full)
	newer, _ := saveCopy(t, copies, "cluster", clusterID)

	intaked := newFakeIntaked(t, reply(200, `{"success":true,"data":{"canonical_id":"edition:`+legacySourceID+`","document_id":"legacy-doc","status":"updated"}}`))
	sender := service.NewIntakedSender(d, copies, intaked.URL, "test-key")

	before, err := sender.Status(t.Context(), newer.ID)
	if err != nil || before == nil || !before.OlderInIntaked || before.NewerInIntaked || before.URL != intaked.URL+"/flow/doc/legacy-doc" {
		t.Fatalf("status before update = %+v, %v", before, err)
	}

	after := sendCopy(t, sender, newer.ID)
	if after.Error != "" || after.OlderInIntaked || after.NewerInIntaked || after.URL != intaked.URL+"/flow/doc/legacy-doc" {
		t.Fatalf("after update = %+v", after)
	}
	if got := intaked.received()[0]["source_id"]; got != legacySourceID {
		t.Errorf("source_id = %v, want %q", got, legacySourceID)
	}
}

// A failed update keeps the previous document's link and source_id intact so
// the reader can see what is still in intaked and try again.
func TestIntakedFailedUpdateKeepsExistingDocument(t *testing.T) {
	d, copies, clusterID, full := copiesFixture(t)
	first, _ := saveCopy(t, copies, "cluster", clusterID)
	intaked := newFakeIntaked(t, receipt("created"), reply(422, ""), receipt("updated"))
	sender := service.NewIntakedSender(d, copies, intaked.URL, "test-key")

	sent1 := sendCopy(t, sender, first.ID)
	execSeed(t, d, `UPDATE articles SET extracted_text = 'Changed report.' WHERE id = ?`, full)
	second, _ := saveCopy(t, copies, "cluster", clusterID)

	failed := sendCopy(t, sender, second.ID)
	if failed.Error == "" || !failed.OlderInIntaked || failed.NewerInIntaked || failed.URL != sent1.URL {
		t.Fatalf("failed update = %+v", failed)
	}
	// v1 is still what is in intaked, with no error of its own.
	status1, err := sender.Status(t.Context(), first.ID)
	if err != nil || status1 == nil || status1.Error != "" || status1.OlderInIntaked || status1.NewerInIntaked || status1.URL != sent1.URL {
		t.Fatalf("v1 after failed v2 update = %+v, %v", status1, err)
	}

	// Retrying v2 succeeds and replaces the same document.
	retried := sendCopy(t, sender, second.ID)
	if retried.Error != "" || retried.OlderInIntaked || retried.NewerInIntaked || retried.URL != sent1.URL {
		t.Fatalf("retried update = %+v", retried)
	}
	reqs := intaked.received()
	if len(reqs) != 3 || reqs[1]["source_id"] != reqs[0]["source_id"] || reqs[2]["source_id"] != reqs[0]["source_id"] {
		t.Errorf("source_ids drifted across retry: %v", reqs)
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

func TestIntakedRemovesSentDocument(t *testing.T) {
	d, copies, clusterID, full := copiesFixture(t)
	first, _ := saveCopy(t, copies, "cluster", clusterID)
	var mu sync.Mutex
	var deletes []string
	var deleteAuth []string
	failNext := true
	intaked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/ingest":
			receipt("created")(w)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/documents/edition/"):
			mu.Lock()
			deletes = append(deletes, r.URL.Path)
			deleteAuth = append(deleteAuth, r.Header.Get("Authorization"))
			fail := failNext
			failNext = false
			mu.Unlock()
			if fail {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			reply(200, `{"success":true,"data":{"canonical_id":"edition:x","document_id":"doc-1","status":"deleted"}}`)(w)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(intaked.Close)
	sender := service.NewIntakedSender(d, copies, intaked.URL, "test-key")

	// Removing an unsent copy is a no-op with zero requests.
	if got, err := sender.Remove(t.Context(), first.ID); err != nil || got.Error != "" || got.Sent != nil {
		t.Fatalf("remove unsent = %+v, %v", got, err)
	}
	if _, err := sender.Remove(t.Context(), 999); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("remove missing = %v, want ErrNotFound", err)
	}

	sent1 := sendCopy(t, sender, first.ID)
	// First remove fails (401): keeps local state and link.
	failed, err := sender.Remove(t.Context(), first.ID)
	if err != nil || !strings.Contains(failed.Error, "refused Edition’s key") || failed.Sent == nil || failed.Sent.URL != sent1.URL {
		t.Fatalf("failed remove = %+v, %v", failed, err)
	}
	if status, err := sender.Status(t.Context(), first.ID); err != nil || status == nil || status.URL != sent1.URL || status.Error != "" {
		t.Fatalf("status after failed remove = %+v, %v", status, err)
	}

	// Second remove succeeds: clears local state so copy can be sent again.
	removed, err := sender.Remove(t.Context(), first.ID)
	if err != nil || removed.Error != "" || removed.Sent != nil {
		t.Fatalf("removed = %+v, %v", removed, err)
	}
	if status, err := sender.Status(t.Context(), first.ID); err != nil || status != nil {
		t.Fatalf("status after remove = %+v, %v", status, err)
	}
	wantPath := fmt.Sprintf("/documents/edition/copy:cluster:%d", clusterID)
	if len(deletes) != 2 || deletes[0] != wantPath || deleteAuth[0] != "Bearer test-key" {
		t.Errorf("deletes = %v auth = %v", deletes, deleteAuth)
	}

	// Older copy refuses to remove a newer copy that is already in intaked.
	execSeed(t, d, `UPDATE articles SET extracted_text = 'Updated body.' WHERE id = ?`, full)
	second, _ := saveCopy(t, copies, "cluster", clusterID)
	sendCopy(t, sender, second.ID)
	kept, err := sender.Remove(t.Context(), first.ID)
	if err != nil || kept.Error != "" || kept.Sent == nil || !kept.Sent.NewerInIntaked || len(deletes) != 2 {
		t.Fatalf("older copy remove = %+v, %v after %d deletes", kept, err, len(deletes))
	}
}

func TestIntakedRemoveAnswers(t *testing.T) {
	for name, tc := range map[string]struct {
		replies  []func(http.ResponseWriter)
		requests int
		problem  string
		cleared  bool
	}{
		"already gone":    {[]func(http.ResponseWriter){reply(404, `{"success":false,"error":"no document matches canonical_id 'edition:x'"}`)}, 1, "", true},
		"route missing":   {[]func(http.ResponseWriter){reply(404, "")}, 1, "doesn’t support removing", false},
		"not supported":   {[]func(http.ResponseWriter){reply(405, "")}, 1, "doesn’t support removing", false},
		"recovers":        {[]func(http.ResponseWriter){reply(503, ""), reply(200, `{"success":true,"data":{"status":"deleted"}}`)}, 2, "", true},
		"lost reply 404":  {[]func(http.ResponseWriter){nil, reply(404, `{"success":false,"error":"no document matches canonical_id 'edition:x'"}`)}, 2, "", true},
		"stays down":      {[]func(http.ResponseWriter){reply(503, "")}, 3, "had a problem (HTTP 503)", false},
		"unconfirmed 200": {[]func(http.ResponseWriter){reply(200, `{"success":true,"data":{"status":"other"}}`)}, 3, "didn’t confirm removal", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d, copies, clusterID, _ := copiesFixture(t)
			saved, _ := saveCopy(t, copies, "cluster", clusterID)
			var mu sync.Mutex
			count := 0
			intaked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					receipt("created")(w)
					return
				}
				mu.Lock()
				count++
				next := tc.replies[min(count, len(tc.replies))-1]
				mu.Unlock()
				if next == nil {
					panic(http.ErrAbortHandler)
				}
				next(w)
			}))
			t.Cleanup(intaked.Close)
			sender := service.NewIntakedSender(d, copies, intaked.URL, "test-key")
			sendCopy(t, sender, saved.ID)

			got, err := sender.Remove(t.Context(), saved.ID)
			if err != nil {
				t.Fatalf("Remove: %v", err)
			}
			if (tc.problem == "") != (got.Error == "") || !strings.Contains(got.Error, tc.problem) {
				t.Errorf("result = %+v, want problem %q", got, tc.problem)
			}
			if (got.Sent == nil) != tc.cleared {
				t.Errorf("cleared = %v, want %v (%+v)", got.Sent == nil, tc.cleared, got)
			}
			if count != tc.requests {
				t.Errorf("delete requests = %d, want %d", count, tc.requests)
			}
		})
	}
}

// Removing a pre-change document uses its stored legacy source_id with hash.
func TestIntakedRemovesPreChangeDocument(t *testing.T) {
	d, copies, clusterID, _ := copiesFixture(t)
	first, _ := saveCopy(t, copies, "cluster", clusterID)
	var oldHash string
	if err := d.QueryRow(t.Context(), `SELECT evidence_hash FROM story_copies WHERE id = ?`, first.ID).Scan(&oldHash); err != nil {
		t.Fatal(err)
	}
	legacySourceID := fmt.Sprintf("copy:cluster:%d:%s", clusterID, oldHash[:16])
	execSeed(t, d, `INSERT INTO story_intaked_documents (kind, target_id, source_id, document_id, copy_id, partly_searchable, updated_at)
		VALUES ('cluster', ?, ?, 'legacy-doc', ?, 0, '2026-12-22T10:00:00.000000000Z')`, clusterID, legacySourceID, first.ID)

	var gotPath string
	intaked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		reply(200, `{"success":true,"data":{"status":"deleted"}}`)(w)
	}))
	t.Cleanup(intaked.Close)
	sender := service.NewIntakedSender(d, copies, intaked.URL, "test-key")

	got, err := sender.Remove(t.Context(), first.ID)
	if err != nil || got.Error != "" || got.Sent != nil {
		t.Fatalf("Remove = %+v, %v", got, err)
	}
	if want := "/documents/edition/" + legacySourceID; gotPath != want {
		t.Errorf("DELETE path = %q, want %q", gotPath, want)
	}
}

func TestIntakedRemoveKeepsKeyFromRedirect(t *testing.T) {
	d, copies, clusterID, _ := copiesFixture(t)
	saved, _ := saveCopy(t, copies, "cluster", clusterID)
	elsewhereHits := 0
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		elsewhereHits++
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(elsewhere.Close)
	intaked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			receipt("created")(w)
			return
		}
		w.Header().Set("Location", elsewhere.URL+r.URL.Path)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	t.Cleanup(intaked.Close)
	sender := service.NewIntakedSender(d, copies, intaked.URL, "test-key")
	sendCopy(t, sender, saved.ID)
	got, err := sender.Remove(t.Context(), saved.ID)
	if err != nil || got.Error == "" || got.Sent == nil || elsewhereHits != 0 {
		t.Errorf("result = %+v, err = %v, redirected hits = %d", got, err, elsewhereHits)
	}
}
