package api

import (
	"context"
	"net/http"
	"time"
)

func (h *handlers) generateSocialBrief(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var body struct {
		Window string `json:"window"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	brief, err := h.socialBrief.Generate(ctx, body.Window)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, brief)
}
