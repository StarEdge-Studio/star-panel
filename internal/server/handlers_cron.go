package server

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/staredge-studio/star-panel/internal/security"
	"github.com/staredge-studio/star-panel/internal/service"
)

func (s *Server) registerCronRoutes() {
	s.mux.HandleFunc("GET /api/cron", s.requireAuth(s.handleListCron))
	s.mux.HandleFunc("POST /api/cron", s.requireAuth(s.handleAddCron))
	s.mux.HandleFunc("POST /api/cron/{line_index}/toggle", s.requireAuth(s.handleToggleCron))
	s.mux.HandleFunc("DELETE /api/cron/{line_index}", s.requireAuth(s.handleDeleteCron))
}

func (s *Server) handleListCron(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	writeJSON(w, http.StatusOK, service.ListScheduledTasks())
}

func (s *Server) handleAddCron(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Schedule string `json:"schedule"`
		Command  string `json:"command"`
		Comment  string `json:"comment"`
		Enabled  *bool  `json:"enabled"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	enabled := true
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	res, err := service.AddCronJob(body.Schedule, body.Command, body.Comment, enabled)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "cron.add", body.Schedule, body.Command, "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleToggleCron(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	idx, err := strconv.Atoi(r.PathValue("line_index"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid line_index")
		return
	}
	res, err := service.ToggleCronJob(idx)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "cron.toggle", fmt.Sprintf("line:%d", idx), "", "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeleteCron(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	idx, err := strconv.Atoi(r.PathValue("line_index"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid line_index")
		return
	}
	res, err := service.DeleteCronJob(idx)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "cron.delete", fmt.Sprintf("line:%d", idx), "", "ok")
	writeJSON(w, http.StatusOK, res)
}
