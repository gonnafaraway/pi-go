package roam

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
)

func (s *Server) models(w http.ResponseWriter, r *http.Request) {
	names, err := s.workspace.Models(r.Context())
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(names)
}

func (s *Server) sessions(w http.ResponseWriter, r *http.Request) {
	current, rows, err := s.workspace.Sessions(r.Context())
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"active": current, "sessions": rows})
}

func (s *Server) resume(w http.ResponseWriter, r *http.Request) {
	var body struct{ ID string }
	if !readJSON(w, r, &body) || body.ID == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	err := s.workspace.Resume(r.Context(), body.ID)
	switch {
	case errors.Is(err, os.ErrNotExist):
		w.WriteHeader(http.StatusNotFound)
	case err != nil:
		w.WriteHeader(http.StatusInternalServerError)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
