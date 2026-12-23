package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

func offlineResponse(w http.ResponseWriter, value any, err error) {
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		writeServiceError(w, err)
		return
	}
	b, err := json.Marshal(value)
	if err != nil || len(b)+1 > service.OfflineMaxBytes {
		WriteError(w, http.StatusInternalServerError, "invalid offline response")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(append(b, '\n'))
}

func (h *handlers) offlineSync(w http.ResponseWriter, r *http.Request) {
	page, err := h.stream.OfflineSync(r.Context(), r.URL.Query().Get("cursor"))
	offlineResponse(w, page, err)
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
	offlineResponse(w, text, err)
}

func (h *handlers) offlineRevalidate(w http.ResponseWriter, r *http.Request) {
	var input struct {
		model.OfflineLibrary
		IDs []int64 `json:"article_ids"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, service.OfflineMaxBytes)
	if !decodeJSONBody(w, r, &input) {
		return
	}
	result, err := h.stream.OfflineRevalidate(r.Context(), input.OfflineLibrary, input.IDs)
	offlineResponse(w, result, err)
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
	offlineResponse(w, result, err)
}
