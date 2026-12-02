package server

import (
	"bufio"
	"context"
	"net/http"

	"github.com/staredge-studio/star-panel/internal/security"
	"github.com/staredge-studio/star-panel/internal/service"
	"github.com/staredge-studio/star-panel/internal/sudo"
)

func (s *Server) registerContainerRoutes() {
	s.mux.HandleFunc("GET /api/containers/runtimes", s.requireAuth(s.handleContainerRuntimes))
	s.mux.HandleFunc("GET /api/containers", s.requireAuth(s.handleListContainers))
	s.mux.HandleFunc("POST /api/containers/create", s.requireAuth(s.handleCreateContainer))
	s.mux.HandleFunc("POST /api/containers/{container_id}/action", s.requireAuth(s.handleContainerAction))
	s.mux.HandleFunc("GET /api/containers/{container_id}/inspect", s.requireAuth(s.handleInspectContainer))
	s.mux.HandleFunc("GET /api/containers/{container_id}/logs", s.requireAuth(s.handleContainerLogs))
	s.mux.HandleFunc("GET /api/containers/ws/logs/{runtime}/{container_id}", s.handleWSContainerLogs)
	s.mux.HandleFunc("GET /api/containers/images", s.requireAuth(s.handleListImages))
	s.mux.HandleFunc("POST /api/containers/images/pull", s.requireAuth(s.handlePullImage))
	s.mux.HandleFunc("POST /api/containers/images/remove", s.requireAuth(s.handleRemoveImage))
	s.mux.HandleFunc("GET /api/containers/resources", s.requireAuth(s.handleContainerResources))
	s.mux.HandleFunc("GET /api/containers/stacks", s.requireAuth(s.handleContainerStacks))
}

func (s *Server) handleContainerRuntimes(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	writeJSON(w, http.StatusOK, map[string]any{"runtimes": service.DetectContainerRuntimes(s.DB, sudo.GetContext(user.SessionID))})
}

func (s *Server) handleListContainers(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	rt := r.URL.Query().Get("runtime")
	if rt == "" {
		rt = "all"
	}
	writeJSON(w, http.StatusOK, service.ListAllContainers(s.DB, rt, sudo.GetContext(user.SessionID)))
}

func (s *Server) handleCreateContainer(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	res, err := service.CreateAndRunContainer(s.DB, body, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rt := strSetting(body["runtime"], "docker")
	name := strSetting(body["name"], strSetting(body["image"], ""))
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "container.create", rt+":"+name, "image="+strSetting(body["image"], ""), "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleContainerAction(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	cid := r.PathValue("container_id")
	var body struct {
		Runtime string `json:"runtime"`
		Action  string `json:"action"`
		Force   bool   `json:"force"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	res, err := service.ContainerAction(s.DB, body.Runtime, cid, body.Action, body.Force, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "container."+body.Action, body.Runtime+":"+cid, "", "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleInspectContainer(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	cid := r.PathValue("container_id")
	rt := r.URL.Query().Get("runtime")
	res, err := service.InspectContainer(s.DB, rt, cid, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"inspect": res})
}

func (s *Server) handleContainerLogs(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	cid := r.PathValue("container_id")
	rt := r.URL.Query().Get("runtime")
	tail := queryInt(r, "tail", 200, 10, 2000)
	ts := queryBool(r, "timestamps", true)
	logs, err := service.GetContainerLogs(s.DB, rt, cid, tail, ts, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs})
}

func (s *Server) handleWSContainerLogs(w http.ResponseWriter, r *http.Request) {
	conn, user, ok := s.upgradeAuthedWS(w, r)
	if !ok {
		return
	}
	defer conn.Close()
	ws := &safeWS{conn: conn}

	rt := r.PathValue("runtime")
	cid := r.PathValue("container_id")
	tail := queryInt(r, "tail", 100, 10, 2000)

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

	cmd, reader, err := service.StreamContainerLogsCmd(ctx, s.DB, rt, cid, tail, sudo.GetContext(user.SessionID))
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

func (s *Server) handleListImages(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	rt := r.URL.Query().Get("runtime")
	if rt == "" {
		rt = "all"
	}
	writeJSON(w, http.StatusOK, service.ListAllImages(s.DB, rt, sudo.GetContext(user.SessionID)))
}

func (s *Server) handlePullImage(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Runtime string `json:"runtime"`
		Image   string `json:"image"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if body.Runtime == "" {
		body.Runtime = "docker"
	}
	res, err := service.PullImage(s.DB, body.Runtime, body.Image, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "container.image_pull", body.Runtime+":"+body.Image, "", "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRemoveImage(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Runtime string `json:"runtime"`
		ImageID string `json:"image_id"`
		Force   bool   `json:"force"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	res, err := service.RemoveImage(s.DB, body.Runtime, body.ImageID, body.Force, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "container.image_remove", body.Runtime+":"+body.ImageID, "", "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleContainerResources(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	rt := r.URL.Query().Get("runtime")
	if rt == "" {
		rt = "all"
	}
	writeJSON(w, http.StatusOK, service.ListNetworksAndVolumes(s.DB, rt, sudo.GetContext(user.SessionID)))
}

func (s *Server) handleContainerStacks(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	writeJSON(w, http.StatusOK, map[string]any{"stacks": service.ListComposeStacks(s.DB, sudo.GetContext(user.SessionID))})
}
