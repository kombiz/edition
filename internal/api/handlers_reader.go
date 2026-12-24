package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/service"
)

const (
	readerBase  = "/api/greader.php"
	readerAPI   = readerBase + "/reader/api/0/"
	readerList  = "user/-/state/com.google/reading-list"
	readerRead  = "user/-/state/com.google/read"
	readerStar  = "user/-/state/com.google/starred"
	readerLabel = "user/-/label/"
)

func (h *handlers) registerReader(mux *http.ServeMux) {
	mux.HandleFunc("GET "+readerAPI+"subscription/list", h.readerAuth(h.readerSubscriptions))
	mux.HandleFunc("GET "+readerAPI+"tag/list", h.readerAuth(h.readerTags))
	mux.HandleFunc("GET "+readerAPI+"stream/items/ids", h.readerAuth(h.readerIDs))
}

func (h *handlers) readerAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		token, ok := bearerToken(r.Header.Get("Authorization"))
		if !ok || token == "" || !h.auth.validBearerToken(r, token) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func readerFeed(id int64) string {
	return "feed/" + strconv.FormatInt(id, 10)
}

type readerCategory struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type readerSubscription struct {
	ID         string           `json:"id"`
	Title      string           `json:"title"`
	URL        string           `json:"url"`
	HTMLURL    string           `json:"htmlUrl"`
	Categories []readerCategory `json:"categories"`
}

func (h *handlers) readerSubscriptions(w http.ResponseWriter, r *http.Request) {
	feeds, err := h.feeds.ListFeeds(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	subs := make([]readerSubscription, 0, len(feeds))
	for _, f := range feeds {
		sub := readerSubscription{ID: readerFeed(f.ID), Title: f.Title, URL: f.URL, HTMLURL: f.SiteURL, Categories: []readerCategory{}}
		if f.CategoryName != "" {
			sub.Categories = append(sub.Categories, readerCategory{ID: readerLabel + f.CategoryName, Label: f.CategoryName})
		}
		subs = append(subs, sub)
	}
	WriteJSON(w, http.StatusOK, map[string]any{"subscriptions": subs})
}

func (h *handlers) readerTags(w http.ResponseWriter, r *http.Request) {
	feeds, err := h.feeds.ListFeeds(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	tags := []map[string]string{{"id": readerStar}}
	seen := make(map[string]bool)
	for _, f := range feeds {
		if name := f.CategoryName; name != "" && !seen[name] {
			tags = append(tags, map[string]string{"id": readerLabel + name, "type": "folder"})
			seen[name] = true
		}
	}
	WriteJSON(w, http.StatusOK, map[string]any{"tags": tags})
}

func readerQuery(r *http.Request) (service.ReaderQuery, bool) {
	p := r.URL.Query()
	q := service.ReaderQuery{Limit: 1000}
	switch stream := p.Get("s"); stream {
	case readerList:
	case readerStar:
		q.Saved = true
	default:
		raw, ok := strings.CutPrefix(stream, "feed/")
		id, err := strconv.ParseInt(raw, 10, 64)
		if !ok || err != nil || id <= 0 {
			return q, false
		}
		q.FeedID = id
	}
	if p.Has("xt") {
		if p.Get("xt") != readerRead {
			return q, false
		}
		q.Unread = true
	}
	if p.Has("ot") {
		since, err := strconv.ParseInt(p.Get("ot"), 10, 64)
		if err != nil || since < 0 || since > 253402300799 {
			return q, false
		}
		q.FetchedSince = db.FormatTime(time.Unix(since, 0))
	}
	if p.Has("n") {
		n, err := strconv.Atoi(p.Get("n"))
		if err != nil || n < 1 || n > 1000 {
			return q, false
		}
		q.Limit = n
	}
	if p.Has("c") {
		cursor, err := strconv.ParseInt(p.Get("c"), 10, 64)
		if err != nil || cursor <= 0 {
			return q, false
		}
		q.BeforeID = cursor
	}
	return q, true
}

func (h *handlers) readerIDs(w http.ResponseWriter, r *http.Request) {
	q, ok := readerQuery(r)
	if !ok {
		WriteError(w, http.StatusBadRequest, "invalid stream query")
		return
	}
	ids, more, err := h.stream.ReaderIDs(r.Context(), q)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	type ref struct {
		ID string `json:"id"`
	}
	page := struct {
		Refs         []ref  `json:"itemRefs"`
		Continuation string `json:"continuation,omitempty"`
	}{Refs: make([]ref, len(ids))}
	for i, id := range ids {
		page.Refs[i].ID = strconv.FormatInt(id, 10)
	}
	if more {
		page.Continuation = page.Refs[len(ids)-1].ID
	}
	WriteJSON(w, http.StatusOK, page)
}
