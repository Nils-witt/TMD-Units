package server

import (
	"net/http"

	"nilswitt.dev/tmd-kit/buildinfo"
)

// handleVersion returns the build information of tmd-kit buildinfo, as the
// other TMD services do. Public, so the login page footer can show it.
func (s *Server) handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, buildinfo.Get())
}
