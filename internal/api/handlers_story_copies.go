package api

import (
	"context"
	"net/http"

	"github.com/obra/edition/internal/service"
)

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
	sent, err := h.copySend(r.Context(), saved.ID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	WriteJSON(w, status, map[string]any{"copy": saved, "created": created, "sent": sent})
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
	sent, err := h.copySend(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"copy": saved, "sent": sent})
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

// copySend returns the intaked state for a copy or its story, or nil.
func (h *handlers) copySend(ctx context.Context, id int64) (*service.StoryCopySend, error) {
	if h.intaked == nil {
		return nil, nil
	}
	return h.intaked.Status(ctx, id)
}

// sendStoryCopy sends one copy to intaked. A delivery that failed answers 200
// with the reason, because the reader can try again.
func (h *handlers) sendStoryCopy(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	sent, err := h.intaked.Send(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"sent": sent})
}

// removeStoryCopySend removes the story's document from intaked. A failed
// removal answers 200 with the reason and existing send state so the reader
// keeps the link and can try again.
func (h *handlers) removeStoryCopySend(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	result, err := h.intaked.Remove(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, result)
}
