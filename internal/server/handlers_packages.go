package server

import (
	"net/http"
	"strings"

	"github.com/staredge-studio/star-panel/internal/security"
	"github.com/staredge-studio/star-panel/internal/service"
	"github.com/staredge-studio/star-panel/internal/sudo"
)

func (s *Server) registerPackagesRoutes() {
	s.mux.HandleFunc("GET /api/packages/distro", s.requireAuth(s.handlePackagesDistro))
	s.mux.HandleFunc("GET /api/packages", s.requireAuth(s.handlePackagesOverview))
	s.mux.HandleFunc("GET /api/packages/search", s.requireAuth(s.handlePackagesSearch))
	s.mux.HandleFunc("POST /api/packages/action", s.requireAuth(s.handlePackagesAction))
}

func (s *Server) handlePackagesDistro(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	writeJSON(w, http.StatusOK, service.DetectDistroAndPM())
}

func (s *Server) handlePackagesOverview(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	search := r.URL.Query().Get("search")
	incUpdates := queryBool(r, "include_updates", true)
	writeJSON(w, http.StatusOK, service.GetPackagesOverview(search, incUpdates))
}

func (s *Server) handlePackagesSearch(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	q := r.URL.Query().Get("q")
	res, err := service.SearchRepoPackages(q)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePackagesAction(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Action   string   `json:"action"`
		Packages []string `json:"packages"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	res, err := service.RunPackageAction(body.Action, body.Packages, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	detail := strings.Join(body.Packages, ", ")
	if detail == "" {
		detail = body.Action
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "packages."+body.Action, strSetting(res["manager"], ""), detail, "ok")
	writeJSON(w, http.StatusOK, res)
}
