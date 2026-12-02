package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/staredge-studio/star-panel/internal/security"
	"github.com/staredge-studio/star-panel/internal/service"
	"github.com/staredge-studio/star-panel/internal/sudo"
)

func (s *Server) registerCaddyRoutes() {
	s.mux.HandleFunc("GET /api/caddy/status", s.requireAuth(s.handleCaddyStatus))
	s.mux.HandleFunc("GET /api/caddy/sites", s.requireAuth(s.handleCaddyListSites))
	s.mux.HandleFunc("POST /api/caddy/sites/preview", s.requireAuth(s.handleCaddyPreviewSite))
	s.mux.HandleFunc("POST /api/caddy/sites", s.requireAuth(s.handleCaddyCreateSite))
	s.mux.HandleFunc("PUT /api/caddy/sites/{site_id}", s.requireAuth(s.handleCaddyUpdateSite))
	s.mux.HandleFunc("DELETE /api/caddy/sites/{site_id}", s.requireAuth(s.handleCaddyDeleteSite))
	s.mux.HandleFunc("GET /api/caddy/global", s.requireAuth(s.handleCaddyGetGlobal))
	s.mux.HandleFunc("POST /api/caddy/global/preview", s.requireAuth(s.handleCaddyPreviewGlobal))
	s.mux.HandleFunc("PUT /api/caddy/global", s.requireAuth(s.handleCaddyUpdateGlobal))
	s.mux.HandleFunc("GET /api/caddy/raw", s.requireAuth(s.handleCaddyGetRaw))
	s.mux.HandleFunc("PUT /api/caddy/raw", s.requireAuth(s.handleCaddySaveRaw))
	s.mux.HandleFunc("POST /api/caddy/format", s.requireAuth(s.handleCaddyFormat))
	s.mux.HandleFunc("POST /api/caddy/validate", s.requireAuth(s.handleCaddyValidate))
	s.mux.HandleFunc("POST /api/caddy/apply", s.requireAuth(s.handleCaddyApply))
	s.mux.HandleFunc("GET /api/caddy/live-config", s.requireAuth(s.handleCaddyLiveConfig))
	s.mux.HandleFunc("GET /api/caddy/snapshots", s.requireAuth(s.handleCaddySnapshots))
	s.mux.HandleFunc("POST /api/caddy/snapshots/{snapshot_id}/rollback", s.requireAuth(s.handleCaddyRollback))
}

func (s *Server) handleCaddyStatus(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	writeJSON(w, http.StatusOK, service.GetCaddyStatus(s.DB, sudo.GetContext(user.SessionID)))
}

func (s *Server) handleCaddyListSites(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	writeJSON(w, http.StatusOK, service.LoadCaddyfileState(s.DB, sudo.GetContext(user.SessionID)))
}

func (s *Server) handleCaddyPreviewSite(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"caddyfile": service.GenerateSiteCaddyfile(body)})
}

func (s *Server) handleCaddyCreateSite(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	autoReload := boolSetting(body["auto_reload"], false)
	res, err := service.CreateSiteInCaddyfile(s.DB, body, user.Username, sudo.GetContext(user.SessionID), autoReload)
	if err != nil {
		writeError(w, caddyErrStatus(err), err.Error())
		return
	}
	site, _ := res["site"].(map[string]any)
	name := strSetting(body["name"], "site")
	if site != nil {
		if n := strSetting(site["name"], ""); n != "" {
			name = n
		}
	}
	doms := sliceSetting(body["domains"])
	if site != nil {
		if sd := sliceSetting(site["domains"]); len(sd) > 0 {
			doms = sd
		}
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "caddy.site_create", name, strings.Join(doms, ", "), "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCaddyUpdateSite(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	siteID := r.PathValue("site_id")
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	autoReload := boolSetting(body["auto_reload"], false)
	res, err := service.UpdateSiteInCaddyfile(s.DB, siteID, body, user.Username, sudo.GetContext(user.SessionID), autoReload)
	if err != nil {
		writeError(w, caddyErrStatus(err), err.Error())
		return
	}
	site, _ := res["site"].(map[string]any)
	name := siteID
	if site != nil {
		if n := strSetting(site["name"], ""); n != "" {
			name = n
		}
	}
	doms := sliceSetting(body["domains"])
	if site != nil {
		if sd := sliceSetting(site["domains"]); len(sd) > 0 {
			doms = sd
		}
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "caddy.site_update", name, strings.Join(doms, ", "), "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCaddyDeleteSite(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	siteID := r.PathValue("site_id")
	autoReload := queryBool(r, "auto_reload", false)
	res, err := service.DeleteSiteInCaddyfile(s.DB, siteID, user.Username, sudo.GetContext(user.SessionID), autoReload)
	if err != nil {
		writeError(w, caddyErrStatus(err), err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "caddy.site_delete", siteID, "", "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCaddyGetGlobal(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	state := service.LoadCaddyfileState(s.DB, sudo.GetContext(user.SessionID))
	writeJSON(w, http.StatusOK, map[string]any{
		"caddyfile_path": state["caddyfile_path"],
		"can_write":      state["can_write"],
		"requires_sudo":  state["requires_sudo"],
		"global_options": state["global_options"],
	})
}

func (s *Server) handleCaddyPreviewGlobal(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Options map[string]any `json:"options"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"raw_block": service.RenderGlobalOptions(body.Options)})
}

func (s *Server) handleCaddyUpdateGlobal(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Mode       string         `json:"mode"`
		Options    map[string]any `json:"options"`
		RawBlock   string         `json:"raw_block"`
		AutoReload bool           `json:"auto_reload"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if body.Mode == "" {
		body.Mode = "form"
	}
	res, err := service.UpdateGlobalOptionsInCaddyfile(s.DB, body.Mode, body.Options, body.RawBlock, user.Username, sudo.GetContext(user.SessionID), body.AutoReload)
	if err != nil {
		writeError(w, caddyErrStatus(err), err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "caddy.global_update",
		strSetting(res["caddyfile_path"], "Caddyfile"), "mode="+body.Mode, "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCaddyGetRaw(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	state := service.LoadCaddyfileState(s.DB, sudo.GetContext(user.SessionID))
	writeJSON(w, http.StatusOK, map[string]any{
		"caddyfile_path": state["caddyfile_path"],
		"readable":       state["readable"],
		"read_error":     state["read_error"],
		"can_write":      state["can_write"],
		"requires_sudo":  state["requires_sudo"],
		"write_error":    state["write_error"],
		"content":        state["full_caddyfile"],
	})
}

func (s *Server) handleCaddySaveRaw(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Content        string `json:"content"`
		Comment        string `json:"comment"`
		ValidateSyntax *bool  `json:"validate_syntax"`
		AutoReload     bool   `json:"auto_reload"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if body.Comment == "" {
		body.Comment = "Edit full Caddyfile"
	}
	valSyntax := true
	if body.ValidateSyntax != nil {
		valSyntax = *body.ValidateSyntax
	}
	res, err := service.SaveRawCaddyfile(s.DB, body.Content, user.Username, body.Comment, sudo.GetContext(user.SessionID), valSyntax, body.AutoReload)
	if err != nil {
		writeError(w, caddyErrStatus(err), err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "caddy.raw_save",
		strSetting(res["caddyfile_path"], "Caddyfile"), body.Comment, "ok")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCaddyFormat(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Caddyfile string `json:"caddyfile"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	writeJSON(w, http.StatusOK, service.FormatCaddyfileText(s.DB, body.Caddyfile))
}

func (s *Server) handleCaddyValidate(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Caddyfile *string `json:"caddyfile"`
	}
	_ = decodeJSON(r, &body)
	text := ""
	if body.Caddyfile != nil {
		text = *body.Caddyfile
	} else {
		state := service.LoadCaddyfileState(s.DB, sudo.GetContext(user.SessionID))
		text = strSetting(state["full_caddyfile"], "")
	}
	writeJSON(w, http.StatusOK, service.ValidateCaddyfile(s.DB, text))
}

func (s *Server) handleCaddyApply(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Comment string `json:"comment"`
	}
	_ = decodeJSON(r, &body)
	if body.Comment == "" {
		body.Comment = "Reload Caddyfile"
	}
	res, err := service.ApplyCaddyConfig(s.DB, user.Username, body.Comment, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, caddyErrStatus(err), err.Error())
		return
	}
	st := "ok"
	if !boolSetting(res["ok"], false) {
		st = "error"
	}
	detail := strSetting(res["message"], strSetting(res["error"], ""))
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "caddy.reload",
		strSetting(res["caddyfile_path"], "Caddyfile"), detail, st)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCaddyLiveConfig(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	writeJSON(w, http.StatusOK, service.GetLiveCaddyConfig(s.DB))
}

func (s *Server) handleCaddySnapshots(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	writeJSON(w, http.StatusOK, map[string]any{"snapshots": service.ListCaddySnapshots(s.DB, 30)})
}

func (s *Server) handleCaddyRollback(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	snapID, err := strconv.ParseInt(r.PathValue("snapshot_id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid snapshot id")
		return
	}
	var body struct {
		AutoReload *bool `json:"auto_reload"`
	}
	_ = decodeJSON(r, &body)
	autoReload := true
	if body.AutoReload != nil {
		autoReload = *body.AutoReload
	}
	res, err := service.RollbackCaddySnapshot(s.DB, snapID, user.Username, sudo.GetContext(user.SessionID), autoReload)
	if err != nil {
		writeError(w, caddyErrStatus(err), err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "caddy.rollback", fmt.Sprintf("snapshot:%d", snapID), "", "ok")
	writeJSON(w, http.StatusOK, res)
}
