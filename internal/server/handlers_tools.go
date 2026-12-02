package server

import (
	"errors"
	"net/http"

	"github.com/staredge-studio/star-panel/internal/security"
	"github.com/staredge-studio/star-panel/internal/service"
	"github.com/staredge-studio/star-panel/internal/sudo"
)

func (s *Server) registerToolsRoutes() {
	// Mirrors
	s.mux.HandleFunc("GET /api/tools/mirrors", s.requireAuth(s.handleToolsGetMirrors))
	s.mux.HandleFunc("POST /api/tools/mirrors/system", s.requireAuth(s.handleToolsApplySystemMirror))
	s.mux.HandleFunc("POST /api/tools/mirrors/system/restore", s.requireAuth(s.handleToolsRestoreSystemMirror))
	s.mux.HandleFunc("POST /api/tools/mirrors/language", s.requireAuth(s.handleToolsApplyLangMirror))
	s.mux.HandleFunc("POST /api/tools/mirrors/benchmark", s.requireAuth(s.handleToolsBenchmarkMirrors))

	// Docker proxy & mirrors
	s.mux.HandleFunc("GET /api/tools/docker", s.requireAuth(s.handleToolsGetDocker))
	s.mux.HandleFunc("PUT /api/tools/docker/proxy", s.requireAuth(s.handleToolsSaveDockerProxy))
	s.mux.HandleFunc("PUT /api/tools/docker/mirrors", s.requireAuth(s.handleToolsSaveDockerMirrors))
	s.mux.HandleFunc("PUT /api/tools/docker/client-proxy", s.requireAuth(s.handleToolsSaveDockerClientProxy))

	// System & shell proxy
	s.mux.HandleFunc("GET /api/tools/proxy", s.requireAuth(s.handleToolsGetProxy))
	s.mux.HandleFunc("PUT /api/tools/proxy", s.requireAuth(s.handleToolsSaveProxy))
	s.mux.HandleFunc("POST /api/tools/proxy/test", s.requireAuth(s.handleToolsTestProxy))

	// Network diagnostics
	s.mux.HandleFunc("POST /api/tools/network/diagnose", s.requireAuth(s.handleToolsNetworkDiagnose))

	// System quick utilities
	s.mux.HandleFunc("GET /api/tools/system", s.requireAuth(s.handleToolsGetSystem))
	s.mux.HandleFunc("PUT /api/tools/system/identity", s.requireAuth(s.handleToolsUpdateIdentity))
	s.mux.HandleFunc("POST /api/tools/system/swap", s.requireAuth(s.handleToolsManageSwap))
	s.mux.HandleFunc("PUT /api/tools/system/hosts", s.requireAuth(s.handleToolsSaveHosts))
}

func toolsErrStatus(err error) int {
	var permErr *service.ErrToolsPermission
	if errors.As(err, &permErr) {
		return http.StatusForbidden
	}
	return http.StatusBadRequest
}

func (s *Server) handleToolsGetMirrors(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	writeJSON(w, http.StatusOK, service.GetToolsMirrors(s.DB, sudo.GetContext(user.SessionID)))
}

func (s *Server) handleToolsApplySystemMirror(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		PresetID  string `json:"preset_id"`
		CustomURL string `json:"custom_url"`
		SyncAfter bool   `json:"sync_after"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	res, err := service.ApplySystemMirror(s.DB, body.PresetID, body.CustomURL, body.SyncAfter, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, toolsErrStatus(err), err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "tools.mirror_system", strSetting(res["family"], "system"), strSetting(res["target_base"], body.PresetID), "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleToolsRestoreSystemMirror(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	res, err := service.RestoreSystemMirror(s.DB, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, toolsErrStatus(err), err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "tools.mirror_restore", "system", "restored backup", "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleToolsApplyLangMirror(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Tool      string `json:"tool"`
		PresetID  string `json:"preset_id"`
		CustomURL string `json:"custom_url"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	res, err := service.ApplyLanguageMirror(body.Tool, body.PresetID, body.CustomURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "tools.mirror_lang", body.Tool, strSetting(res["url"], body.PresetID), "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleToolsBenchmarkMirrors(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	writeJSON(w, http.StatusOK, service.BenchmarkMirrors())
}

func (s *Server) handleToolsGetDocker(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	writeJSON(w, http.StatusOK, service.GetToolsDocker(s.DB, sudo.GetContext(user.SessionID)))
}

func (s *Server) handleToolsSaveDockerProxy(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		HTTPProxy     string `json:"http_proxy"`
		HTTPSProxy    string `json:"https_proxy"`
		NoProxy       string `json:"no_proxy"`
		RestartDocker bool   `json:"restart_docker"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	res, err := service.SaveDockerDaemonProxy(body.HTTPProxy, body.HTTPSProxy, body.NoProxy, body.RestartDocker, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, toolsErrStatus(err), err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "tools.docker_proxy", "dockerd", body.HTTPSProxy, "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleToolsSaveDockerMirrors(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		RegistryMirrors    []string `json:"registry_mirrors"`
		InsecureRegistries []string `json:"insecure_registries"`
		RestartDocker      bool     `json:"restart_docker"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	res, err := service.SaveDockerDaemonMirrors(s.DB, body.RegistryMirrors, body.InsecureRegistries, body.RestartDocker, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, toolsErrStatus(err), err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "tools.docker_mirrors", "daemon.json", "updated mirrors", "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleToolsSaveDockerClientProxy(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		HTTPProxy  string `json:"http_proxy"`
		HTTPSProxy string `json:"https_proxy"`
		NoProxy    string `json:"no_proxy"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	res, err := service.SaveDockerClientProxy(body.HTTPProxy, body.HTTPSProxy, body.NoProxy)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "tools.docker_client_proxy", "~/.docker/config.json", body.HTTPSProxy, "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleToolsGetProxy(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	writeJSON(w, http.StatusOK, service.GetToolsProxy(sudo.GetContext(user.SessionID)))
}

func (s *Server) handleToolsSaveProxy(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Scope       string `json:"scope"`
		Enabled     bool   `json:"enabled"`
		HTTPProxy   string `json:"http_proxy"`
		HTTPSProxy  string `json:"https_proxy"`
		AllProxy    string `json:"all_proxy"`
		NoProxy     string `json:"no_proxy"`
		LinkShellRC bool   `json:"link_shell_rc"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if body.Scope == "" {
		body.Scope = "user"
	}
	res, err := service.SaveToolsProxy(body.Scope, body.Enabled, body.HTTPProxy, body.HTTPSProxy, body.AllProxy, body.NoProxy, body.LinkShellRC, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, toolsErrStatus(err), err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "tools.proxy_save", body.Scope, body.HTTPSProxy, "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleToolsTestProxy(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		ProxyURL  string `json:"proxy_url"`
		TargetURL string `json:"target_url"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	writeJSON(w, http.StatusOK, service.TestProxyConnectivity(body.ProxyURL, body.TargetURL))
}

func (s *Server) handleToolsNetworkDiagnose(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Mode     string `json:"mode"`
		Target   string `json:"target"`
		Port     int    `json:"port"`
		ProxyURL string `json:"proxy_url"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	res, err := service.RunNetworkDiagnostic(body.Mode, body.Target, body.Port, body.ProxyURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleToolsGetSystem(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	writeJSON(w, http.StatusOK, service.GetToolsSystem(sudo.GetContext(user.SessionID)))
}

func (s *Server) handleToolsUpdateIdentity(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Hostname   string `json:"hostname"`
		Timezone   string `json:"timezone"`
		NTPEnabled *bool  `json:"ntp_enabled"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	res, err := service.UpdateSystemIdentity(body.Hostname, body.Timezone, body.NTPEnabled, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, toolsErrStatus(err), err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "tools.system_identity", body.Hostname, body.Timezone, "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleToolsManageSwap(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Action       string `json:"action"`
		SizeMB       int    `json:"size_mb"`
		Swappiness   *int   `json:"swappiness"`
		PersistFstab bool   `json:"persist_fstab"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	res, err := service.ManageSystemSwap(body.Action, body.SizeMB, body.Swappiness, body.PersistFstab, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, toolsErrStatus(err), err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "tools.swap_"+body.Action, "/swapfile", "", "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleToolsSaveHosts(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Content string `json:"content"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	res, err := service.SaveHostsFile(s.DB, body.Content, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, toolsErrStatus(err), err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "tools.hosts_save", "/etc/hosts", "updated hosts", "ok")
	writeJSON(w, http.StatusOK, res)
}
