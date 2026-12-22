package api

import (
	"net/http"

	"github.com/obra/edition/internal/service"
)

func (h *handlers) tagReview(w http.ResponseWriter, r *http.Request) {
	review, err := h.stream.GetTagReview(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, review)
}

func (h *handlers) saveTagRule(w http.ResponseWriter, r *http.Request) {
	var rule service.TagRule
	if !decodeJSONBody(w, r, &rule) {
		return
	}
	if err := h.stream.SaveTagRule(r.Context(), rule); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) finishTagReview(w http.ResponseWriter, r *http.Request) {
	if err := h.stream.FinishTagReview(r.Context()); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
