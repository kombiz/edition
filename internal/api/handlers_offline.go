package api

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

func offlineResponse(w http.ResponseWriter, r *http.Request, value any, err error) {
	offlineResponseLimit(w, r, value, err, service.OfflineMaxBytes)
}

func offlineResponseLimit(w http.ResponseWriter, r *http.Request, value any, err error, limit int) {
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		writeServiceError(w, err)
		return
	}
	b, err := json.Marshal(value)
	if err != nil || len(b)+1 > limit {
		WriteError(w, http.StatusInternalServerError, "invalid offline response")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Add("Vary", "Accept-Encoding")
	b = append(b, '\n')
	if len(b) >= 512 && r.Header.Get("Accept-Encoding") == "deflate" {
		var compressed bytes.Buffer
		z := zlib.NewWriter(&compressed)
		_, _ = z.Write(b)
		_ = z.Close()
		if compressed.Len() < len(b) {
			w.Header().Set("Content-Encoding", "deflate")
			b = compressed.Bytes()
		}
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	_, _ = w.Write(b)
}

func (h *handlers) offlineTopics(w http.ResponseWriter, r *http.Request) {
	var input struct {
		model.OfflineLibrary
		IDs           []int64  `json:"topic_ids"`
		KnownVersions []string `json:"known_versions"`
		MaxBytes      int      `json:"max_bytes"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, service.OfflineMaxBytes)
	if !decodeJSONBody(w, r, &input) {
		return
	}
	if input.MaxBytes == 0 {
		input.MaxBytes = service.OfflineMaxBytes
	}
	pages, err := h.stream.OfflineTopics(r.Context(), input.OfflineLibrary, input.IDs, input.KnownVersions, input.MaxBytes)
	offlineResponseLimit(w, r, pages, err, input.MaxBytes)
}

func (h *handlers) offlineTopic(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	page, err := h.stream.OfflineTopic(r.Context(), id, r.URL.Query().Get("cursor"))
	offlineResponse(w, r, page, err)
}

func (h *handlers) offlinePaper(w http.ResponseWriter, r *http.Request) {
	paper, err := h.stream.OfflinePaper(r.Context())
	offlineResponse(w, r, paper, err)
}

func (h *handlers) offlineSync(w http.ResponseWriter, r *http.Request) {
	page, err := h.stream.OfflineSync(r.Context(), r.URL.Query().Get("cursor"))
	offlineResponse(w, r, page, err)
}

func (h *handlers) offlineImage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	bitmap, err := h.stream.OfflineImage(r.Context(), id, r.URL.Query().Get("version"))
	offlineResponse(w, r, bitmap, err)
}

func (h *handlers) offlineArticle(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	var offset int64
	if q.Has("offset") {
		value, err := strconv.ParseInt(q.Get("offset"), 10, 64)
		if err != nil {
			WriteError(w, http.StatusBadRequest, "invalid offset")
			return
		}
		offset = value
	}
	text, err := h.stream.OfflineText(r.Context(), id, q.Get("version"), offset)
	offlineResponse(w, r, text, err)
}

func (h *handlers) offlineRevalidate(w http.ResponseWriter, r *http.Request) {
	var input struct {
		model.OfflineLibrary
		KnownVersions []string `json:"known_versions"`
		IDs           []int64  `json:"article_ids"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, service.OfflineMaxBytes)
	if !decodeJSONBody(w, r, &input) {
		return
	}
	result, err := h.stream.OfflineRevalidate(r.Context(), input.OfflineLibrary, input.IDs, input.KnownVersions)
	offlineResponse(w, r, result, err)
}

func (h *handlers) offlineRead(w http.ResponseWriter, r *http.Request) {
	var input struct {
		model.OfflineLibrary
		Reads []model.OfflineRead `json:"reads"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, service.OfflineMaxBytes)
	if !decodeJSONBody(w, r, &input) {
		return
	}
	result, err := h.mutations.OfflineRead(r.Context(), input.OfflineLibrary, input.Reads)
	offlineResponse(w, r, result, err)
}
