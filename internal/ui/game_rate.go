package ui

import (
	"context"
	"net/http"

	"modavd/internal/emu"
)

func (s *server) handleGameRate(w http.ResponseWriter, r *http.Request) {
	i, ok := pathIndex(w, r)
	if !ok {
		return
	}
	backend, ok := s.mgr.(interface {
		GameRate(context.Context, int) (emu.GameRate, error)
	})
	if !ok {
		writeJSON(w, http.StatusOK, emu.GameRate{Index: i, State: "unsupported"})
		return
	}
	result, err := backend.GameRate(r.Context(), i)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
