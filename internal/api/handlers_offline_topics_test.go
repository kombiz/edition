package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/obra/edition/internal/model"
)

func TestOfflineTopics(t *testing.T) {
	app := newAPITestApp(t, nil)
	ctx := t.Context()
	feed := app.seedFeed(t, ctx, "https://island.invalid/rss", "Ferries")
	coast := app.seedTopic(t, ctx, "coast", "Coast")
	sea := app.seedTopic(t, ctx, "sea", "Sea")
	tide := app.seedArticle(t, ctx, feed, "tides", time.Now(), false)
	fog := app.seedArticle(t, ctx, feed, "fog", time.Now(), false)
	app.assignTopic(t, ctx, tide, coast)
	app.assignTopic(t, ctx, fog, sea)
	identity := app.offlinePage(t, "").OfflineLibrary
	request := func(library model.OfflineLibrary, ids []int64, versions []string) *http.Response {
		return app.requestJSON(t, "POST", "/api/offline/topics", map[string]any{
			"library_id": library.LibraryID, "generation": library.Generation,
			"topic_ids": ids, "known_versions": versions,
		})
	}
	type result struct {
		TopicID int64 `json:"topic_id"`
		Version string
		Page    *model.OfflineTopic
	}
	batch := func(ids []int64, versions []string) []result {
		t.Helper()
		var got struct {
			model.OfflineLibrary
			Results []result
		}
		offlineJSON(t, request(identity, ids, versions), &got)
		if got.OfflineLibrary != identity || len(got.Results) == 0 || len(got.Results) > len(ids) {
			t.Fatal("wrong batch scope or size")
		}
		for i, r := range got.Results {
			if r.TopicID != ids[i] || r.Version == "" {
				t.Fatal("results out of order or missing version")
			}
			if r.Page != nil && (r.Page.TopicID != r.TopicID || r.Page.OfflineLibrary != identity) {
				t.Fatal("page from a different topic or library")
			}
		}
		return got.Results
	}
	ids := []int64{sea, coast}
	first := batch(ids, nil)
	if len(first) != 2 || first[0].Page.Sections[0].Sources[0] != fog || first[1].Page.Sections[0].Sources[0] != tide {
		t.Fatal("missing first pages")
	}
	versions := []string{first[0].Version, first[1].Version}
	again := batch(ids, versions)
	if len(again) != 2 || again[0].Page != nil || again[1].Page != nil || again[1].Version != versions[1] {
		t.Fatal("retransmitted unchanged pages")
	}
	app.offlineExec(t, "UPDATE articles SET title='Tidal bore' WHERE id=?", tide)
	edited := batch(ids, versions)
	if edited[0].Page != nil || edited[1].Version == versions[1] || edited[1].Page.Sections[0].Title != "Tidal bore" {
		t.Fatal("missed a title change with the same unread count")
	}
	versions[1] = edited[1].Version
	app.offlineExec(t, "UPDATE articles SET is_read=1 WHERE id=?", tide)
	empty := batch(ids, versions)
	if empty[0].Page != nil || empty[1].Page == nil || len(empty[1].Page.Sections) != 0 {
		t.Fatal("unread-to-empty must replace the cached page")
	}
	reversed := batch([]int64{coast, sea}, versions)
	if reversed[0].Page == nil || reversed[1].Page == nil {
		t.Fatal("reused a different section")
	}

	wrong := identity
	wrong.Generation += "-other"
	for _, c := range []struct {
		response *http.Response
		want     int
	}{
		{request(wrong, ids, nil), 409}, {request(identity, []int64{sea, sea}, nil), 400},
		{request(identity, ids, versions[:1]), 400}, {request(identity, nil, nil), 400},
		{request(identity, make([]int64, 17), nil), 400},
	} {
		readAPIResponse(t, c.response)
		if c.response.StatusCode != c.want {
			t.Fatalf("status %d, want %d", c.response.StatusCode, c.want)
		}
	}
	// Two 40 KiB overviews cannot share one response. Continue exactly at the first omitted topic.
	for i, id := range ids {
		a := app.seedArticle(t, ctx, feed, fmt.Sprintf("lead%d", i), time.Now(), false)
		b := app.seedArticle(t, ctx, feed, fmt.Sprintf("detail%d", i), time.Now(), false)
		app.assignTopic(t, ctx, a, id)
		group := app.seedCluster(t, ctx, fmt.Sprintf("Harbor %d", i), a, b)
		app.offlineExec(t, "UPDATE story_clusters SET overview_md=? WHERE id=?", strings.Repeat("tide", 10240), group)
	}
	one := batch(ids, nil)
	if len(one) != 1 || one[0].Page == nil {
		t.Fatal("expected a bounded prefix")
	}
	two := batch(ids[len(one):], nil)
	if len(two) != 1 || two[0].Page == nil {
		t.Fatal("omitted section could not be fetched")
	}
	mixed := batch(ids, []string{one[0].Version, ""})
	if len(mixed) != 2 || mixed[0].Page != nil || mixed[1].Page == nil {
		t.Fatal("unchanged entry should leave room for the second section")
	}

	// Large readers can take both changes in one reply, with identical page boundaries.
	wide := func(limit int) *http.Response {
		return app.requestJSON(t, "POST", "/api/offline/topics", map[string]any{
			"library_id": identity.LibraryID, "generation": identity.Generation,
			"topic_ids": ids, "max_bytes": limit,
		})
	}
	for _, limit := range []int{-1, 65535, 262145} {
		resp := wide(limit)
		readAPIResponse(t, resp)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("accepted budget %d", limit)
		}
	}
	resp := wide(256 * 1024)
	body := readAPIResponse(t, resp)
	var both model.OfflineTopics
	if resp.StatusCode != 200 || len(body) <= 65536 || len(body) > 256*1024 || json.Unmarshal(body, &both) != nil || len(both.Results) != 2 {
		t.Fatalf("expected both full pages, status %d, %d bytes", resp.StatusCode, len(body))
	}
	for i, v := range []string{one[0].Version, two[0].Version} {
		if both.Results[i].Page == nil || both.Results[i].Version != v {
			t.Fatalf("page %d depends on response capacity", i)
		}
	}
}
