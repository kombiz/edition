package api

import "net/http"

func (h *handlers) weeklyBriefing(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	brief, err := h.stream.WeeklyBriefing(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, brief)
}

func (h *handlers) listSubjectFollows(w http.ResponseWriter, r *http.Request) {
	follows, err := h.stream.ListSubjectFollows(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, follows)
}

func (h *handlers) setSubjectFollow(w http.ResponseWriter, r *http.Request) {
	if err := h.stream.SetSubjectFollow(r.Context(), r.PathValue("kind"), r.PathValue("key"), r.Method == http.MethodPut); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
