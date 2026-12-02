package server

import (
	"bufio"
	"context"
	"net/http"

	"github.com/staredge-studio/star-panel/internal/security"
	"github.com/staredge-studio/star-panel/internal/service"
	"github.com/staredge-studio/star-panel/internal/sudo"
)

func (s *Server) registerSystemdRoutes() {
	s.mux.HandleFunc("GET /api/systemd/units", s.requireAuth(s.handleListSystemdUnits))
	s.mux.HandleFunc("GET /api/systemd/units/{unit}/detail", s.requireAuth(s.handleSystemdUnitDetail))
	s.mux.HandleFunc("POST /api/systemd/units/{unit}/action", s.requireAuth(s.handleSystemdUnitAction))
	s.mux.HandleFunc("PUT /api/systemd/units/{unit}/dropin", s.requireAuth(s.handleSystemdSaveDropin))
	s.mux.HandleFunc("POST /api/systemd/services", s.requireAuth(s.handleSystemdCreateService))
	s.mux.HandleFunc("GET /api/systemd/journal", s.requireAuth(s.handleSystemdJournal))
	s.mux.HandleFunc("GET /api/systemd/ws/journal", s.handleWSJournal)
}

func (s *Server) handleListSystemdUnits(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	q := r.URL.Query()
	writeJSON(w, http.StatusOK, service.ListSystemdUnits(q.Get("scope"), q.Get("unit_type"), q.Get("search")))
}

func (s *Server) handleSystemdUnitDetail(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	unit := r.PathValue("unit")
	scope := r.URL.Query().Get("scope")
	if scope == "" {
		scope = "system"
	}
	res, err := service.GetSystemdUnitDetail(unit, scope, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSystemdUnitAction(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	unit := r.PathValue("unit")
	var body struct {
		Action string `json:"action"`
		Scope  string `json:"scope"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if body.Scope == "" {
		body.Scope = "system"
	}
	sudoCtx := sudo.GetContext(user.SessionID)
	res, err := service.PerformSystemdUnitAction(unit, body.Action, body.Scope, sudoCtx)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	detail := ""
	if sudoCtx.NeedsSudoPrefix() {
		detail = "sudo"
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "systemd."+body.Action, body.Scope+":"+unit, detail, "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSystemdSaveDropin(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	unit := r.PathValue("unit")
	var body struct {
		Content string `json:"content"`
		Scope   string `json:"scope"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if body.Scope == "" {
		body.Scope = "system"
	}
	res, err := service.SaveSystemdDropin(unit, body.Content, body.Scope, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "systemd.dropin_save", body.Scope+":"+unit, strSetting(res["path"], ""), "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSystemdCreateService(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	scope := strSetting(body["scope"], "system")
	res, err := service.CreateCustomSystemdService(body, scope, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "systemd.service_create",
		strSetting(res["unit"], ""), strSetting(res["path"], ""), "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSystemdJournal(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	q := r.URL.Query()
	scope := q.Get("scope")
	if scope == "" {
		scope = "system"
	}
	lines := queryInt(r, "lines", 120, 10, 1000)
	res, err := service.GetJournalLogs(q.Get("unit"), scope, lines, q.Get("since"), q.Get("priority"), sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleWSJournal(w http.ResponseWriter, r *http.Request) {
	conn, user, ok := s.upgradeAuthedWS(w, r)
	if !ok {
		return
	}
	defer conn.Close()
	ws := &safeWS{conn: conn}

	q := r.URL.Query()
	scope := q.Get("scope")
	if scope == "" {
		scope = "system"
	}
	lines := queryInt(r, "lines", 50, 10, 1000)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				cancel()
				return
			}
		}
	}()

	cmd, reader, err := service.StreamJournalCmd(ctx, q.Get("unit"), scope, lines, sudo.GetContext(user.SessionID))
	if err != nil {
		_ = ws.WriteJSON(map[string]any{"type": "error", "message": err.Error()})
		return
	}
	defer func() {
		cancel()
		_ = reader.Close()
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}()

	br := bufio.NewReader(reader)
	for {
		line, err := br.ReadString('\n')
		if line != "" {
			if werr := ws.WriteJSON(map[string]any{"type": "log", "line": line}); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}
