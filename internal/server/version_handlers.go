package server

import (
	"go-unit-mangement/internal/version"
	"net/http"
)

type versionResponse struct {
	Commit  string `json:"commit"`
	Version string `json:"version,omitempty"`
}

// handleVersion returns build metadata (git commit, and tag if the build was
// made from a tagged release). Public, so the login page footer can show it.
func (s *Server) handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, versionResponse{Commit: version.Commit, Version: version.Version})
}
