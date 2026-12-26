package api

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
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
	mux.HandleFunc("POST "+readerBase+"/accounts/ClientLogin", h.readerLogin)
	mux.HandleFunc("GET "+readerAPI+"token", h.readerAuth(h.readerToken))
	mux.HandleFunc("GET "+readerAPI+"subscription/list", h.readerAuth(h.readerSubscriptions))
	mux.HandleFunc("GET "+readerAPI+"tag/list", h.readerAuth(h.readerTags))
	mux.HandleFunc("GET "+readerAPI+"stream/items/ids", h.readerAuth(h.readerIDs))
	mux.HandleFunc("POST "+readerAPI+"stream/items/contents", h.readerAuth(h.readerContents))
	mux.HandleFunc("POST "+readerAPI+"edit-tag", h.readerAuth(h.readerEdit))
}

// Reader clients send the Edition API token as their application password.
// The login result is a credential, encoded without padding for ClientLogin.
// Validate against Edition on every request so revocation works immediately.
func (h *handlers) readerLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Error=BadAuthentication", http.StatusBadRequest)
		return
	}
	token := r.PostForm.Get("Passwd")
	if r.PostForm.Get("Email") == "" || token == "" || !h.auth.validBearerToken(r, token) {
		http.Error(w, "Error=BadAuthentication", http.StatusForbidden)
		return
	}
	_, _ = io.WriteString(w, "Auth="+base64.RawURLEncoding.EncodeToString([]byte(token))+"\n")
}

func (h *handlers) readerWriteToken(r *http.Request) string {
	mac := hmac.New(sha256.New, h.auth.secret)
	_, _ = io.WriteString(mac, "edition/reader/write/"+r.Header.Get("Authorization"))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (h *handlers) readerToken(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, h.readerWriteToken(r))
}

func (h *handlers) readerAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		header := r.Header.Get("Authorization")
		token, ok := bearerToken(header)
		if auth, found := strings.CutPrefix(header, "GoogleLogin auth="); found {
			decoded, err := base64.RawURLEncoding.DecodeString(auth)
			token, ok = string(decoded), err == nil
		}
		if !ok || token == "" || !h.auth.validBearerToken(r, token) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost {
			r.Body = http.MaxBytesReader(w, r.Body, 96<<10)
			if err := r.ParseForm(); err != nil {
				WriteError(w, http.StatusBadRequest, "invalid Reader form")
				return
			}
			if !hmac.Equal([]byte(r.PostForm.Get("T")), []byte(h.readerWriteToken(r))) {
				http.Error(w, "Invalid token", http.StatusForbidden)
				return
			}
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

const readerItem = "tag:google.com,2005:reader/item/"

// NetNewsWire posts each item as a full Google Reader ID, whose final
// component is the 16-digit hex representation of the decimal itemRef.
func readerItems(values []string, limit int) ([]int64, error) {
	if len(values) == 0 || len(values) > limit {
		return nil, service.ErrInvalidInput
	}
	ids := make([]int64, 0, len(values))
	for _, value := range values {
		suffix, ok := strings.CutPrefix(value, readerItem)
		id, err := strconv.ParseInt(suffix, 16, 64)
		if !ok || len(suffix) != 16 || err != nil || id <= 0 {
			return nil, service.ErrInvalidInput
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func readerContent(a model.Article) string {
	// The feed poller, extractor and importer sanitize HTML on ingestion.
	if a.ExtractedHTML != "" {
		return a.ExtractedHTML
	}
	if a.ContentHTML != "" {
		return a.ContentHTML
	}
	return strings.ReplaceAll(html.EscapeString(cmp.Or(a.ExtractedText, a.ContentText)), "\n", "<br>")
}

func (h *handlers) readerContents(w http.ResponseWriter, r *http.Request) {
	ids, err := readerItems(r.PostForm["i"], 150)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	articles, err := h.stream.ReaderArticles(r.Context(), ids)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	items := make([]map[string]any, 0, len(articles))
	for _, a := range articles {
		categories := []string{readerList}
		if a.IsRead {
			categories = append(categories, readerRead)
		}
		if a.IsSaved {
			categories = append(categories, readerStar)
		}
		items = append(items, map[string]any{
			"id":    fmt.Sprintf("%s%016x", readerItem, a.ID),
			"title": a.Title, "author": a.Author,
			"published":     a.PublishedAt.Unix(),
			"crawlTimeMsec": strconv.FormatInt(a.FetchedAt.UnixMilli(), 10),
			"timestampUsec": strconv.FormatInt(a.FetchedAt.UnixMicro(), 10),
			"summary":       map[string]string{"content": readerContent(a)},
			"alternate":     []map[string]string{{"href": a.URL}},
			"categories":    categories,
			"origin":        map[string]string{"streamId": readerFeed(a.FeedID), "title": a.FeedTitle},
		})
	}
	WriteJSON(w, http.StatusOK, map[string]any{"id": readerList, "updated": time.Now().Unix(), "items": items})
}

func (h *handlers) readerEdit(w http.ResponseWriter, r *http.Request) {
	form := r.PostForm
	ids, err := readerItems(form["i"], 1000)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if len(form["a"])+len(form["r"]) != 1 {
		WriteError(w, http.StatusBadRequest, "expected a single tag operation")
		return
	}
	var state string
	switch cmp.Or(form.Get("a"), form.Get("r")) {
	case readerRead:
		state = "read"
	case readerStar:
		state = "saved"
	default:
		WriteError(w, http.StatusBadRequest, "unsupported tag")
		return
	}
	if err := h.mutations.SetReaderState(r.Context(), ids, state, form.Has("a")); err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, "OK")
}
