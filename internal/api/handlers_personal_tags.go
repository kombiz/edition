package api

import "net/http"

func (h *handlers) listPersonalTags(w http.ResponseWriter, r *http.Request) {
	list, err := h.stream.ListPersonalTags(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, list)
}

// setPersonalTag adds the reader's tag with PUT and removes it with DELETE.
func (h *handlers) setPersonalTag(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	tags, err := h.stream.SetPersonalTag(r.Context(), r.PathValue("kind"), id, r.PathValue("tag"), r.Method == http.MethodPut)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"my_tags": tags})
}
