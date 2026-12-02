package server

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/staredge-studio/star-panel/internal/security"
	"github.com/staredge-studio/star-panel/internal/service"
	"github.com/staredge-studio/star-panel/internal/sudo"
)

func (s *Server) registerSystemRoutes() {
	s.mux.HandleFunc("GET /api/system/overview", s.requireAuth(s.handleSystemOverview))
	s.mux.HandleFunc("GET /api/system/ws/metrics", s.handleWSMetrics)
	s.mux.HandleFunc("GET /api/system/processes", s.requireAuth(s.handleListProcesses))
	s.mux.HandleFunc("POST /api/system/processes/{pid}/signal", s.requireAuth(s.handleSignalProcess))
	s.mux.HandleFunc("GET /api/system/ports", s.requireAuth(s.handleListPorts))
	s.mux.HandleFunc("GET /api/system/network", s.requireAuth(s.handleGetNetwork))
	s.mux.HandleFunc("GET /api/system/audit", s.requireAuth(s.handleAuditLogs))
	s.mux.HandleFunc("GET /api/system/settings", s.requireAuth(s.handleGetSettings))
	s.mux.HandleFunc("PUT /api/system/settings", s.requireAuth(s.handleUpdateSettings))
}

func (s *Server) handleSystemOverview(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	metrics := service.Telemetry.Sample()
	writeJSON(w, http.StatusOK, map[string]any{
		"host":    service.GetHostInfo(),
		"metrics": metrics,
		"history": service.Telemetry.GetHistory(),
		"disks":   service.GetDiskPartitions(),
	})
}

func (s *Server) handleWSMetrics(w http.ResponseWriter, r *http.Request) {
	conn, _, ok := s.upgradeAuthedWS(w, r)
	if !ok {
		return
	}
	defer conn.Close()
	ws := &safeWS{conn: conn}

	if err := ws.WriteJSON(map[string]any{
		"type":    "init",
		"host":    service.GetHostInfo(),
		"metrics": service.Telemetry.Sample(),
		"history": service.Telemetry.GetHistory(),
		"disks":   service.GetDiskPartitions(),
	}); err != nil {
		return
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			if err := ws.WriteJSON(map[string]any{
				"type":    "tick",
				"metrics": service.Telemetry.Sample(),
				"disks":   service.GetDiskPartitions(),
			}); err != nil {
				return
			}
		}
	}
}

func (s *Server) handleListProcesses(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	search := r.URL.Query().Get("search")
	sortBy := r.URL.Query().Get("sort_by")
	if sortBy == "" {
		sortBy = "cpu"
	}
	limit := queryInt(r, "limit", 150, 10, 500)
	writeJSON(w, http.StatusOK, map[string]any{"processes": service.ListProcesses(search, sortBy, limit)})
}

func (s *Server) handleSignalProcess(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	pid, err := strconv.Atoi(r.PathValue("pid"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid PID")
		return
	}
	var body struct {
		Signal string `json:"signal"`
	}
	_ = decodeJSON(r, &body)
	if body.Signal == "" {
		body.Signal = "TERM"
	}
	sudoCtx := sudo.GetContext(user.SessionID)
	res, err := service.SignalProcess(pid, body.Signal, sudoCtx)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("Failed to signal process %d: %s", pid, err.Error()))
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "process.signal",
		fmt.Sprintf("pid:%d", pid), fmt.Sprintf("Sent %s to %v", body.Signal, res["name"]), "ok")
	res["ok"] = true
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListPorts(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	sudoCtx := sudo.GetContext(user.SessionID)
	writeJSON(w, http.StatusOK, map[string]any{"ports": service.ListListeningPorts(sudoCtx)})
}

func (s *Server) handleGetNetwork(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	sudoCtx := sudo.GetContext(user.SessionID)
	writeJSON(w, http.StatusOK, map[string]any{
		"interfaces": service.ListNetworkInterfaces(),
		"firewall":   service.GetFirewallStatus(sudoCtx),
	})
}

func (s *Server) handleAuditLogs(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	limit := queryInt(r, "limit", 100, 1, 500)
	offset := queryInt(r, "offset", 0, 0, 100000)
	search := r.URL.Query().Get("search")
	writeJSON(w, http.StatusOK, map[string]any{"logs": s.DB.ListAuditLogs(limit, offset, search)})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": s.DB.GetAllSettings(false),
		"data_dir": s.DB.DataDir,
	})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var raw map[string]any
	if err := decodeJSON(r, &raw); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	allowed := map[string]bool{
		"panel_title": true, "base_url": true, "auto_sudo_on_enter": true,
		"session_ttl_hours": true, "caddy_admin_url": true, "caddy_sites_dir": true,
		"caddy_binary": true, "caddy_main_config": true, "caddy_sync_mode": true,
		"docker_socket": true, "podman_socket": true,
		"default_container_runtime": true, "systemd_default_scope": true,
	}
	updates := map[string]any{}
	var keys []string
	for k, v := range raw {
		if allowed[k] && v != nil {
			updates[k] = v
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	if err := s.DB.UpdateSettings(updates); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "settings.update", "panel", strings.Join(keys, ", "), "ok")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "settings": s.DB.GetAllSettings(false)})
}
