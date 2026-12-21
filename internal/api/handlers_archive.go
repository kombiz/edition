package api

import (
	"net/http"
	"time"
)

func (h *handlers) storyMarkdown(w http.ResponseWriter, r *http.Request) {
	if h.archive == nil {
		WriteError(w, http.StatusServiceUnavailable, "archive service unavailable")
		return
	}
	kind := r.PathValue("kind")
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	doc, err := h.archive.BuildMarkdown(r.Context(), kind, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, doc)
}

func (h *handlers) trackStory(w http.ResponseWriter, r *http.Request) {
	if h.archive == nil {
		WriteError(w, http.StatusServiceUnavailable, "archive service unavailable")
		return
	}
	kind := r.PathValue("kind")
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	tracked, err := h.archive.Track(r.Context(), kind, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, tracked)
}

func (h *handlers) untrackStory(w http.ResponseWriter, r *http.Request) {
	if h.archive == nil {
		WriteError(w, http.StatusServiceUnavailable, "archive service unavailable")
		return
	}
	kind := r.PathValue("kind")
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.archive.Untrack(r.Context(), kind, id); err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"tracked": false})
}

func (h *handlers) listTrackedStories(w http.ResponseWriter, r *http.Request) {
	if h.archive == nil {
		WriteError(w, http.StatusServiceUnavailable, "archive service unavailable")
		return
	}
	items, err := h.archive.ListTracked(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{
		"items":               items,
		"karakeep_configured": h.archive.KarakeepConfigured(),
	})
}

func (h *handlers) syncTrackedStories(w http.ResponseWriter, r *http.Request) {
	if h.archive == nil {
		WriteError(w, http.StatusServiceUnavailable, "archive service unavailable")
		return
	}
	synced, err := h.archive.SyncAll(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"synced": synced})
}

func (h *handlers) markStoryUpdatesSeen(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Through time.Time `json:"through"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	if err := h.archive.MarkUpdatesSeen(r.Context(), r.PathValue("kind"), id, body.Through); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
