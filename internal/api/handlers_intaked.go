package api

import (
	"net/http"
	"strconv"
)

func (h *handlers) intakedSources(w http.ResponseWriter, r *http.Request) {
	sources, err := h.intakedReader.Sources(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"sources": sources})
}

func (h *handlers) intakedSearch(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	limit := 0
	if raw := values.Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			WriteError(w, http.StatusBadRequest, "invalid limit")
			return
		}
		limit = parsed
	}
	result, err := h.intakedReader.Search(
		r.Context(),
		values.Get("q"),
		values.Get("source"),
		values.Get("mode"),
		limit,
	)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, result)
}

func (h *handlers) intakedDocument(w http.ResponseWriter, r *http.Request) {
	doc, err := h.intakedReader.GetDocument(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"document": doc})
}
