package api

import "net/http"

func (h *handlers) karakeepArticleNotes(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	// Vary: * makes Cache Storage refuse the response. An older service worker
	// can still be in charge just after an update, and would cache this route.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Vary", "*")
	notes, err := h.karakeepNotes.ForArticle(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, notes)
}
