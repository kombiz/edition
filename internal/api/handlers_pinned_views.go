package api

import (
	"net/http"

	"github.com/obra/edition/internal/service"
)

func writePinnedViews(w http.ResponseWriter, views []service.PinnedView, err error) {
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"views": views})
}

func (h *handlers) listPinnedViews(w http.ResponseWriter, r *http.Request) {
	views, err := h.stream.ListPinnedViews(r.Context())
	writePinnedViews(w, views, err)
}

func (h *handlers) pinView(w http.ResponseWriter, r *http.Request) {
	var view service.PinnedView
	if !decodeJSONBody(w, r, &view) {
		return
	}
	views, err := h.stream.PinView(r.Context(), view)
	writePinnedViews(w, views, err)
}

func (h *handlers) unpinView(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	views, err := h.stream.UnpinView(r.Context(), id)
	writePinnedViews(w, views, err)
}
