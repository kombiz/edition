package api

import "net/http"

func (h *handlers) enrichStory(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if h.enrichment == nil {
		WriteError(w, http.StatusServiceUnavailable, "text generation is not configured")
		return
	}
	if err := h.enrichment.Enqueue(r.Context(), r.PathValue("kind"), id, false); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}
