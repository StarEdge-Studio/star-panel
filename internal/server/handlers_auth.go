package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/staredge-studio/star-panel/internal/security"
	"github.com/staredge-studio/star-panel/internal/service"
	"github.com/staredge-studio/star-panel/internal/sudo"
)

func (s *Server) registerAuthRoutes() {
	s.mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	s.mux.HandleFunc("POST /api/auth/setup", s.handleAuthSetup)
	s.mux.HandleFunc("POST /api/auth/login", s.handleAuthLogin)
	s.mux.HandleFunc("POST /api/auth/logout", s.handleAuthLogout)
	s.mux.HandleFunc("POST /api/auth/password", s.requireAuth(s.handleChangePassword))
	s.mux.HandleFunc("GET /api/auth/sessions", s.requireAuth(s.handleListSessions))
	s.mux.HandleFunc("DELETE /api/auth/sessions/{session_id}", s.requireAuth(s.handleRevokeSession))

	s.mux.HandleFunc("GET /api/auth/sudo/status", s.requireAuth(s.handleSudoStatus))
	s.mux.HandleFunc("POST /api/auth/sudo/enable", s.requireAuth(s.handleSudoEnable))
	s.mux.HandleFunc("POST /api/auth/sudo/disable", s.requireAuth(s.handleSudoDisable))

	s.mux.HandleFunc("GET /api/auth/oidc/presets", s.requireAuth(s.handleOIDCPresets))
	s.mux.HandleFunc("GET /api/auth/oidc/config", s.requireAuth(s.handleGetOIDCConfig))
	s.mux.HandleFunc("PUT /api/auth/oidc/config", s.requireAuth(s.handleUpdateOIDCConfig))
	s.mux.HandleFunc("POST /api/auth/oidc/test", s.requireAuth(s.handleTestOIDC))
	s.mux.HandleFunc("GET /api/auth/oidc/login", s.handleOIDCLogin)
	s.mux.HandleFunc("GET /api/auth/oidc/callback", s.handleOIDCCallback)
}

func (s *Server) resolveBaseURL(r *http.Request) string {
	if configured := strings.TrimRight(strings.TrimSpace(s.DB.GetSettingString("base_url", "", false)), "/"); configured != "" {
		return configured
	}
	proto := r.Header.Get("X-Forwarded-Proto")
	if proto == "" {
		if r.TLS != nil {
			proto = "https"
		} else {
			proto = "http"
		}
	}
	host := r.Header.Get("X-Forwarded-Host")
	if host == "" {
		host = r.Host
	}
	return strings.TrimRight(proto+"://"+host, "/")
}

func (s *Server) resolveRedirectURI(r *http.Request) string {
	if explicit := strings.TrimSpace(s.DB.GetSettingString("oidc_redirect_uri", "", false)); explicit != "" {
		return explicit
	}
	return s.resolveBaseURL(r) + "/api/auth/oidc/callback"
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	user := security.ExtractOptionalUser(r, s.DB)
	cfg := s.DB.GetAllSettings(false)
	oidcEnabled := boolSetting(cfg["oidc_enabled"], false)
	setupRequired := !security.HasAnyLocalUser(s.DB) && !oidcEnabled

	var sudoInfo any = nil
	var userInfo any = nil
	if user != nil {
		sudoInfo = sudo.GetStatus(user.SessionID)
		userInfo = map[string]any{
			"username":     user.Username,
			"display_name": user.DisplayName,
			"email":        user.Email,
			"avatar_url":   user.AvatarURL,
			"auth_method":  user.AuthMethod,
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated":      user != nil,
		"setup_required":     setupRequired,
		"panel_title":        strSetting(cfg["panel_title"], "Star Panel"),
		"version":            s.Version,
		"auto_sudo_on_enter": boolSetting(cfg["auto_sudo_on_enter"], false),
		"sudo":               sudoInfo,
		"allow_local_login":  boolSetting(cfg["allow_local_login"], true) || !oidcEnabled,
		"oidc": map[string]any{
			"enabled":       oidcEnabled,
			"provider_name": strSetting(cfg["oidc_provider_name"], "SSO / OIDC"),
			"preset":        strSetting(cfg["oidc_preset"], "custom"),
			"auto_redirect": boolSetting(cfg["oidc_auto_redirect"], false),
			"redirect_uri":  s.resolveRedirectURI(r),
		},
		"user": userInfo,
	})
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username    string `json:"username"`
		Password    string `json:"password"`
		DisplayName string `json:"display_name"`
		Email       string `json:"email"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if len(strings.TrimSpace(body.Username)) < 2 || len(body.Password) < 6 {
		writeError(w, http.StatusUnprocessableEntity, "Username must be at least 2 chars and password at least 6 chars")
		return
	}
	if security.HasAnyLocalUser(s.DB) {
		writeError(w, http.StatusConflict, "Admin account is already initialized")
		return
	}
	u, err := security.CreateLocalUser(s.DB, body.Username, body.Password, body.DisplayName, body.Email)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ip := security.GetClientIP(r)
	uid := u.ID
	token, sess, err := security.CreateSession(s.DB, u.Username, u.DisplayName, u.Email, "", "local", &uid, ip, r.UserAgent())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	security.SetSessionCookie(w, r, s.DB, token)
	s.DB.RecordAudit(u.Username, "local", ip, "auth.setup", "admin", "Initialized admin account", "ok")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "user": sess})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	cfg := s.DB.GetAllSettings(false)
	if boolSetting(cfg["oidc_enabled"], false) && !boolSetting(cfg["allow_local_login"], true) {
		writeError(w, http.StatusForbidden, "Local password login is disabled; use OIDC SSO")
		return
	}
	ip := security.GetClientIP(r)
	u := security.AuthenticateLocalUser(s.DB, body.Username, body.Password)
	if u == nil {
		actor := body.Username
		if actor == "" {
			actor = "unknown"
		}
		s.DB.RecordAudit(actor, "local", ip, "auth.login", "local", "Invalid credentials", "error")
		writeError(w, http.StatusUnauthorized, "Invalid username or password")
		return
	}
	uid := u.ID
	token, sess, err := security.CreateSession(s.DB, u.Username, u.DisplayName, u.Email, "", "local", &uid, ip, r.UserAgent())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	security.SetSessionCookie(w, r, s.DB, token)
	s.DB.RecordAudit(u.Username, "local", ip, "auth.login", "local", "Signed in with password", "ok")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "user": sess})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if user := security.ExtractOptionalUser(r, s.DB); user != nil {
		security.RevokeSessionByID(s.DB, user.SessionID)
		s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "auth.logout", "session", "", "ok")
	}
	security.ClearSessionCookie(w)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	if user.AuthMethod != "local" {
		writeError(w, http.StatusBadRequest, "Password change is only available for local accounts")
		return
	}
	var body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSON(r, &body); err != nil || len(body.NewPassword) < 6 {
		writeError(w, http.StatusBadRequest, "New password must be at least 6 characters")
		return
	}
	if !security.VerifyUserCurrentPassword(s.DB, user.Username, body.CurrentPassword) {
		writeError(w, http.StatusBadRequest, "Current password is incorrect")
		return
	}
	if _, err := security.UpdateLocalPassword(s.DB, user.Username, body.NewPassword); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "auth.password_change", user.Username, "", "ok")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	writeJSON(w, http.StatusOK, map[string]any{"sessions": security.ListActiveSessions(s.DB, user.SessionID)})
}

func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	sid := r.PathValue("session_id")
	if !security.RevokeSessionByID(s.DB, sid) {
		writeError(w, http.StatusNotFound, "Session not found")
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "auth.session_revoke", sid, "", "ok")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSudoStatus(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	writeJSON(w, http.StatusOK, sudo.GetStatus(user.SessionID))
}

func (s *Server) handleSudoEnable(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Password string `json:"password"`
	}
	_ = decodeJSON(r, &body)
	res, err := sudo.EnableForSession(user.SessionID, body.Password)
	if err != nil {
		if errors.Is(err, sudo.ErrSudoPermission) {
			s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "auth.sudo_enable", "sudo", "Invalid sudo password", "error")
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if res.Active {
		s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "auth.sudo_enable", "sudo", "mode="+res.Mode, "ok")
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSudoDisable(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	sudo.DisableForSession(user.SessionID)
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "auth.sudo_disable", "sudo", "", "ok")
	st := sudo.GetStatus(user.SessionID)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"available":   st.Available,
		"is_root":     st.IsRoot,
		"nopasswd":    st.Nopasswd,
		"user":        st.User,
		"active":      st.Active,
		"mode":        st.Mode,
		"elevated_at": st.ElevatedAt,
	})
}

func (s *Server) handleOIDCPresets(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	writeJSON(w, http.StatusOK, map[string]any{"presets": service.OIDCPresets})
}

func (s *Server) handleGetOIDCConfig(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	cfg := s.DB.GetAllSettings(false)
	writeJSON(w, http.StatusOK, map[string]any{
		"oidc_enabled":          boolSetting(cfg["oidc_enabled"], false),
		"oidc_preset":           strSetting(cfg["oidc_preset"], "custom"),
		"oidc_provider_name":    strSetting(cfg["oidc_provider_name"], "SSO / OIDC"),
		"oidc_issuer_url":       strSetting(cfg["oidc_issuer_url"], ""),
		"oidc_client_id":        strSetting(cfg["oidc_client_id"], ""),
		"oidc_client_secret":    strSetting(cfg["oidc_client_secret"], ""),
		"oidc_has_secret":       boolSetting(cfg["oidc_has_secret"], false),
		"oidc_scopes":           strSetting(cfg["oidc_scopes"], "openid profile email"),
		"oidc_redirect_uri":     strSetting(cfg["oidc_redirect_uri"], ""),
		"computed_redirect_uri": s.resolveRedirectURI(r),
		"oidc_groups_claim":     strSetting(cfg["oidc_groups_claim"], "groups"),
		"oidc_allowed_emails":   sliceSetting(cfg["oidc_allowed_emails"]),
		"oidc_allowed_domains":  sliceSetting(cfg["oidc_allowed_domains"]),
		"oidc_allowed_groups":   sliceSetting(cfg["oidc_allowed_groups"]),
		"oidc_auto_redirect":    boolSetting(cfg["oidc_auto_redirect"], false),
		"allow_local_login":     boolSetting(cfg["allow_local_login"], true),
	})
}

func (s *Server) handleUpdateOIDCConfig(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		OIDCEnabled        bool     `json:"oidc_enabled"`
		OIDCPreset         string   `json:"oidc_preset"`
		OIDCProviderName   string   `json:"oidc_provider_name"`
		OIDCIssuerURL      string   `json:"oidc_issuer_url"`
		OIDCClientID       string   `json:"oidc_client_id"`
		OIDCClientSecret   string   `json:"oidc_client_secret"`
		OIDCScopes         string   `json:"oidc_scopes"`
		OIDCRedirectURI    string   `json:"oidc_redirect_uri"`
		OIDCGroupsClaim    string   `json:"oidc_groups_claim"`
		OIDCAllowedEmails  []string `json:"oidc_allowed_emails"`
		OIDCAllowedDomains []string `json:"oidc_allowed_domains"`
		OIDCAllowedGroups  []string `json:"oidc_allowed_groups"`
		OIDCAutoRedirect   bool     `json:"oidc_auto_redirect"`
		AllowLocalLogin    *bool    `json:"allow_local_login"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	allowLocal := true
	if body.AllowLocalLogin != nil {
		allowLocal = *body.AllowLocalLogin
	}
	if !body.OIDCEnabled && !allowLocal {
		writeError(w, http.StatusBadRequest, "Cannot disable both OIDC and local login")
		return
	}
	if body.OIDCEnabled && (strings.TrimSpace(body.OIDCIssuerURL) == "" || strings.TrimSpace(body.OIDCClientID) == "") {
		writeError(w, http.StatusBadRequest, "Issuer URL and Client ID are required when enabling OIDC")
		return
	}
	if body.OIDCAllowedEmails == nil {
		body.OIDCAllowedEmails = []string{}
	}
	if body.OIDCAllowedDomains == nil {
		body.OIDCAllowedDomains = []string{}
	}
	if body.OIDCAllowedGroups == nil {
		body.OIDCAllowedGroups = []string{}
	}
	if body.OIDCPreset == "" {
		body.OIDCPreset = "custom"
	}
	if body.OIDCProviderName == "" {
		body.OIDCProviderName = "SSO / OIDC"
	}
	if body.OIDCScopes == "" {
		body.OIDCScopes = "openid profile email"
	}
	if body.OIDCGroupsClaim == "" {
		body.OIDCGroupsClaim = "groups"
	}

	updates := map[string]any{
		"oidc_enabled":         body.OIDCEnabled,
		"oidc_preset":          body.OIDCPreset,
		"oidc_provider_name":   body.OIDCProviderName,
		"oidc_issuer_url":      body.OIDCIssuerURL,
		"oidc_client_id":       body.OIDCClientID,
		"oidc_client_secret":   body.OIDCClientSecret,
		"oidc_scopes":          body.OIDCScopes,
		"oidc_redirect_uri":    body.OIDCRedirectURI,
		"oidc_groups_claim":    body.OIDCGroupsClaim,
		"oidc_allowed_emails":  body.OIDCAllowedEmails,
		"oidc_allowed_domains": body.OIDCAllowedDomains,
		"oidc_allowed_groups":  body.OIDCAllowedGroups,
		"oidc_auto_redirect":   body.OIDCAutoRedirect,
		"allow_local_login":    allowLocal,
	}
	if err := s.DB.UpdateSettings(updates); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "oidc.config_update", body.OIDCProviderName,
		fmt.Sprintf("enabled=%v, issuer=%s", body.OIDCEnabled, body.OIDCIssuerURL), "ok")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleTestOIDC(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		IssuerURL string `json:"issuer_url"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	doc, err := service.DiscoverOIDCProvider(body.IssuerURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                               true,
		"issuer":                           doc["issuer"],
		"authorization_endpoint":           doc["authorization_endpoint"],
		"token_endpoint":                   doc["token_endpoint"],
		"userinfo_endpoint":                doc["userinfo_endpoint"],
		"jwks_uri":                         doc["jwks_uri"],
		"scopes_supported":                 sliceSetting(doc["scopes_supported"]),
		"code_challenge_methods_supported": sliceSetting(doc["code_challenge_methods_supported"]),
	})
}

func (s *Server) handleOIDCLogin(w http.ResponseWriter, r *http.Request) {
	next := r.URL.Query().Get("next")
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") {
		next = "/"
	}
	redirectURI := s.resolveRedirectURI(r)
	authURL, err := service.BuildOIDCAuthorizationRedirect(s.DB, redirectURI, next)
	if err != nil {
		http.Redirect(w, r, "/login?error="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	http.Redirect(w, r, authURL, http.StatusFound)
}

func (s *Server) handleOIDCCallback(w http.ResponseWriter, r *http.Request) {
	ip := security.GetClientIP(r)
	q := r.URL.Query()
	if errParam := q.Get("error"); errParam != "" {
		msg := q.Get("error_description")
		if msg == "" {
			msg = errParam
		}
		s.DB.RecordAudit("oidc", "oidc", ip, "auth.oidc_login", "", msg, "error")
		http.Redirect(w, r, "/login?error="+url.QueryEscape(msg), http.StatusFound)
		return
	}
	code := q.Get("code")
	state := q.Get("state")
	if code == "" || state == "" {
		http.Redirect(w, r, "/login?error=Missing+OIDC+code+or+state", http.StatusFound)
		return
	}
	identity, redirectAfter, err := service.ExchangeOIDCCodeAndVerify(s.DB, code, state)
	if err != nil {
		s.DB.RecordAudit("oidc", "oidc", ip, "auth.oidc_login", "", err.Error(), "error")
		http.Redirect(w, r, "/login?error="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	token, _, err := security.CreateSession(s.DB, identity.Username, identity.DisplayName, identity.Email, identity.AvatarURL, "oidc", nil, ip, r.UserAgent())
	if err != nil {
		http.Redirect(w, r, "/login?error="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	res := identity.Email
	if res == "" {
		res = identity.Sub
	}
	s.DB.RecordAudit(identity.Username, "oidc", ip, "auth.oidc_login", res, "Signed in via OIDC SSO", "ok")
	security.SetSessionCookie(w, r, s.DB, token)
	if redirectAfter == "" {
		redirectAfter = "/"
	}
	http.Redirect(w, r, redirectAfter, http.StatusFound)
}

func boolSetting(v any, def bool) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return def
}

func strSetting(v any, def string) string {
	if s, ok := v.(string); ok {
		return s
	}
	return def
}

func sliceSetting(v any) []string {
	out := make([]string, 0)
	switch s := v.(type) {
	case []string:
		return append(out, s...)
	case []any:
		for _, item := range s {
			if st, ok := item.(string); ok {
				out = append(out, st)
			}
		}
	}
	return out
}
