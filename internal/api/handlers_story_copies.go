package api

import "net/http"

// saveStoryCopy keeps a dated copy of a story. A new copy answers 201. When
// nothing changed since the newest copy, it returns that one with 200.
func (h *handlers) saveStoryCopy(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	saved, created, err := h.storyCopies.Save(r.Context(), r.PathValue("kind"), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	WriteJSON(w, status, map[string]any{"copy": saved, "created": created})
}

// listStoryCopies lists every copy, or the ones with ?tag= that contain ?q=.
func (h *handlers) listStoryCopies(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	items, err := h.storyCopies.List(r.Context(), values.Get("q"), values.Get("tag"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *handlers) getStoryCopy(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	saved, err := h.storyCopies.Get(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"copy": saved})
}

func (h *handlers) deleteStoryCopy(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.storyCopies.Delete(r.Context(), id); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
