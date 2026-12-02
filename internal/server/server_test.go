package server_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/staredge-studio/star-panel/internal/config"
	"github.com/staredge-studio/star-panel/internal/database"
	"github.com/staredge-studio/star-panel/internal/server"
	"github.com/staredge-studio/star-panel/internal/service"
	"github.com/staredge-studio/star-panel/internal/sudo"
)

type testEnv struct {
	srv    *server.Server
	ts     *httptest.Server
	client *http.Client
	db     *database.Database
	tmpDir string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	tmp := t.TempDir()
	dataDir := filepath.Join(tmp, "panel-data")
	config.ConfigureSettings(config.ConfigureOptions{DataDir: &dataDir})

	db, err := database.Open(dataDir)
	if err != nil {
		t.Fatalf("database.Open failed: %v", err)
	}
	srv := server.New(db, "test")
	ts := httptest.NewServer(srv.Handler())
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	t.Cleanup(func() {
		ts.Close()
		srv.Close()
		_ = db.Close()
	})
	return &testEnv{srv: srv, ts: ts, client: client, db: db, tmpDir: tmp}
}

func (e *testEnv) doJSON(t *testing.T, method, path string, payload any) (int, map[string]any) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal error: %v", err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.ts.URL+path, body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func (e *testEnv) setupAndLogin(t *testing.T) {
	t.Helper()
	code, st := e.doJSON(t, http.MethodGet, "/api/auth/status", nil)
	if code != 200 || st["setup_required"] != true || st["authenticated"] != false {
		t.Fatalf("unexpected initial auth status: code=%d body=%v", code, st)
	}
	code, res := e.doJSON(t, http.MethodPost, "/api/auth/setup", map[string]any{
		"username":     "admin",
		"password":     "StrongPassword123!",
		"display_name": "Ops Admin",
		"email":        "admin@example.com",
	})
	if code != 200 || res["ok"] != true {
		t.Fatalf("setup failed: code=%d body=%v", code, res)
	}
}

func TestDefaultDataDirInProgramDirectory(t *testing.T) {
	t.Setenv("STAR_PANEL_DATA_DIR", "")
	expected := filepath.Join(config.AppRootDir(), "data")
	if got := config.DefaultDataDir(); got != expected {
		t.Fatalf("expected %s, got %s", expected, got)
	}
	custom := filepath.Join(t.TempDir(), "custom-data")
	t.Setenv("STAR_PANEL_DATA_DIR", custom)
	if got := config.DefaultDataDir(); got != custom {
		t.Fatalf("expected custom %s, got %s", custom, got)
	}
}

func TestHealthAuthAndEmbeddedSPA(t *testing.T) {
	env := newTestEnv(t)

	code, h := env.doJSON(t, http.MethodGet, "/api/health", nil)
	if code != 200 || h["status"] != "ok" {
		t.Fatalf("health check failed: %d %v", code, h)
	}
	code, _ = env.doJSON(t, http.MethodGet, "/api/system/overview", nil)
	if code != 401 {
		t.Fatalf("expected 401 before auth, got %d", code)
	}

	// Verify embedded SPA HTML is served
	resp, err := env.client.Get(env.ts.URL + "/")
	if err != nil {
		t.Fatalf("GET / failed: %v", err)
	}
	htmlBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(htmlBytes), "<title>Star Panel</title>") {
		t.Fatalf("embedded index.html missing or invalid (status=%d)", resp.StatusCode)
	}

	env.setupAndLogin(t)

	_, st := env.doJSON(t, http.MethodGet, "/api/auth/status", nil)
	if st["authenticated"] != true || st["setup_required"] != false || st["auto_sudo_on_enter"] != false {
		t.Fatalf("unexpected status after login: %v", st)
	}

	// Second setup fails with 409
	code, _ = env.doJSON(t, http.MethodPost, "/api/auth/setup", map[string]any{"username": "other", "password": "password123"})
	if code != 409 {
		t.Fatalf("expected 409 on duplicate setup, got %d", code)
	}

	// Active sessions
	_, sessRes := env.doJSON(t, http.MethodGet, "/api/auth/sessions", nil)
	sessList := sessRes["sessions"].([]any)
	if len(sessList) != 1 {
		t.Fatalf("expected 1 session, got %d", len(sessList))
	}

	// Logout invalidates session
	code, _ = env.doJSON(t, http.MethodPost, "/api/auth/logout", nil)
	if code != 200 {
		t.Fatalf("logout failed: %d", code)
	}
	code, _ = env.doJSON(t, http.MethodGet, "/api/system/overview", nil)
	if code != 401 {
		t.Fatalf("expected 401 after logout, got %d", code)
	}

	// Re-login wrong vs right password
	code, _ = env.doJSON(t, http.MethodPost, "/api/auth/login", map[string]any{"username": "admin", "password": "wrong"})
	if code != 401 {
		t.Fatalf("expected 401 on wrong password, got %d", code)
	}
	code, _ = env.doJSON(t, http.MethodPost, "/api/auth/login", map[string]any{"username": "admin", "password": "StrongPassword123!"})
	if code != 200 {
		t.Fatalf("expected 200 on valid login, got %d", code)
	}
	code, _ = env.doJSON(t, http.MethodGet, "/api/system/overview", nil)
	if code != 200 {
		t.Fatalf("expected 200 overview after login, got %d", code)
	}
}

func TestSudoEndpointsAndAutoSudoSetting(t *testing.T) {
	env := newTestEnv(t)
	env.setupAndLogin(t)

	code, res := env.doJSON(t, http.MethodPut, "/api/system/settings", map[string]any{"auto_sudo_on_enter": true})
	if code != 200 || res["settings"].(map[string]any)["auto_sudo_on_enter"] != true {
		t.Fatalf("auto_sudo_on_enter update failed: %d %v", code, res)
	}
	_, st := env.doJSON(t, http.MethodGet, "/api/auth/status", nil)
	if st["auto_sudo_on_enter"] != true {
		t.Fatalf("expected auto_sudo_on_enter=true in /api/auth/status")
	}
	code, sudoSt := env.doJSON(t, http.MethodGet, "/api/auth/sudo/status", nil)
	if code != 200 {
		t.Fatalf("sudo status failed: %d", code)
	}
	if _, ok := sudoSt["available"]; !ok {
		t.Fatalf("missing available field in sudo status")
	}
}

func TestOIDCConfigPKCEAndPolicy(t *testing.T) {
	env := newTestEnv(t)
	env.setupAndLogin(t)

	verifier, challenge := service.GeneratePKCEPair()
	sum := sha256.Sum256([]byte(verifier))
	expected := base64.RawURLEncoding.EncodeToString(sum[:])
	if challenge != expected {
		t.Fatalf("PKCE challenge mismatch: got %s want %s", challenge, expected)
	}

	code, _ := env.doJSON(t, http.MethodPut, "/api/auth/oidc/config", map[string]any{
		"oidc_enabled":         true,
		"oidc_preset":          "authentik",
		"oidc_provider_name":   "Authentik SSO",
		"oidc_issuer_url":      "https://auth.example.com/application/o/star-panel/",
		"oidc_client_id":       "client-123",
		"oidc_client_secret":   "super-secret-value",
		"oidc_scopes":          "openid profile email groups",
		"oidc_groups_claim":    "groups",
		"oidc_allowed_emails":  []string{"alice@example.com"},
		"oidc_allowed_domains": []string{"corp.example.com"},
		"oidc_allowed_groups":  []string{"server-admins"},
		"allow_local_login":    true,
	})
	if code != 200 {
		t.Fatalf("update oidc config failed: %d", code)
	}

	_, pub := env.doJSON(t, http.MethodGet, "/api/auth/oidc/config", nil)
	if pub["oidc_enabled"] != true || pub["oidc_client_secret"] != "••••••••" || pub["oidc_has_secret"] != true {
		t.Fatalf("unexpected public oidc config: %v", pub)
	}
	if dec := env.db.GetSettingString("oidc_client_secret", "", true); dec != "super-secret-value" {
		t.Fatalf("Fernet secret round-trip failed: got %q", dec)
	}

	fullCfg := env.db.GetAllSettings(true)
	if err := service.CheckOIDCAccessPolicy(fullCfg, map[string]any{"email": "alice@example.com", "email_verified": true}); err != nil {
		t.Fatalf("allowed email rejected: %v", err)
	}
	if err := service.CheckOIDCAccessPolicy(fullCfg, map[string]any{"email": "bob@corp.example.com", "email_verified": true}); err != nil {
		t.Fatalf("allowed domain rejected: %v", err)
	}
	if err := service.CheckOIDCAccessPolicy(fullCfg, map[string]any{"email": "outsider@gmail.com", "groups": []string{"server-admins"}}); err != nil {
		t.Fatalf("allowed group rejected: %v", err)
	}
	if err := service.CheckOIDCAccessPolicy(fullCfg, map[string]any{"email": "outsider@gmail.com", "groups": []string{"viewers"}}); err == nil {
		t.Fatalf("expected unauthorized user to be rejected")
	}
}

func TestCaddyDirectCaddyfileCRUDGlobalAndSudoGuard(t *testing.T) {
	env := newTestEnv(t)
	env.setupAndLogin(t)

	caddyfile := filepath.Join(env.tmpDir, "Caddyfile")
	initial := "{\n\tauto_https disable_certs\n}\n\n# Section comment\n(common_headers) {\n\theader -Server\n}\n\naccount.o3.hk:2 {\n\ttls /opt/certs/cdn.cer /opt/certs/cdn.key\n\treverse_proxy localhost:7001\n}\n\nfs.o3.hk:2\n\ttls /opt/certs/cdn.cer /opt/certs/cdn.key\n\treverse_proxy localhost:5244\n}\n\n# Trailing import\nimport /etc/caddy/conf.d/*\n"
	if err := os.WriteFile(caddyfile, []byte(initial), 0o644); err != nil {
		t.Fatalf("write caddyfile: %v", err)
	}
	env.doJSON(t, http.MethodPut, "/api/system/settings", map[string]any{"caddy_main_config": caddyfile})

	// 1. Read & parse
	code, state := env.doJSON(t, http.MethodGet, "/api/caddy/sites", nil)
	if code != 200 {
		t.Fatalf("GET /api/caddy/sites failed: %d", code)
	}
	globOpts := state["global_options"].(map[string]any)["options"].(map[string]any)
	if globOpts["auto_https"] != "disable_certs" {
		t.Fatalf("expected auto_https=disable_certs, got %v", globOpts["auto_https"])
	}
	sites := state["sites"].([]any)
	if len(sites) != 2 {
		t.Fatalf("expected 2 parsed sites, got %d", len(sites))
	}
	fsSite := sites[1].(map[string]any)
	if fsSite["syntax_warning"] == "" {
		t.Fatalf("expected syntax_warning for missing '{' on fs.o3.hk:2")
	}

	// 2. Direct per-site Caddyfile edit
	code, _ = env.doJSON(t, http.MethodPut, "/api/caddy/sites/"+fsSite["id"].(string), map[string]any{
		"edit_mode":     "raw",
		"raw_caddyfile": "fs.o3.hk:2 {\n\ttls /opt/certs/cdn.cer /opt/certs/cdn.key\n\treverse_proxy localhost:5244\n}",
		"auto_reload":   false,
	})
	if code != 200 {
		t.Fatalf("per-site raw edit failed: %d", code)
	}
	afterFixBytes, _ := os.ReadFile(caddyfile)
	afterFix := string(afterFixBytes)
	if !strings.Contains(afterFix, "fs.o3.hk:2 {") || !strings.Contains(afterFix, "(common_headers)") || !strings.Contains(afterFix, "import /etc/caddy/conf.d/*") {
		t.Fatalf("surgical site edit did not preserve surrounding file:\n%s", afterFix)
	}

	// 3. Create new site via visual form (inserted before trailing import)
	code, createRes := env.doJSON(t, http.MethodPost, "/api/caddy/sites", map[string]any{
		"name":        "API Gateway",
		"domains":     []string{"api.example.com"},
		"site_type":   "proxy",
		"enabled":     true,
		"auto_reload": false,
		"config": map[string]any{
			"tls_mode":         "auto",
			"upstreams":        []string{"127.0.0.1:8000", "127.0.0.1:8001"},
			"lb_policy":        "least_conn",
			"compression":      true,
			"security_headers": true,
		},
	})
	if code != 200 {
		t.Fatalf("create site failed: %d %v", code, createRes)
	}
	createdSite := createRes["site"].(map[string]any)
	cfTextBytes, _ := os.ReadFile(caddyfile)
	cfText := string(cfTextBytes)
	if strings.Index(cfText, "api.example.com") > strings.Index(cfText, "import /etc/caddy/conf.d/*") {
		t.Fatalf("new site should be inserted before trailing import:\n%s", cfText)
	}

	// 4. Disable & re-enable site
	code, disRes := env.doJSON(t, http.MethodPut, "/api/caddy/sites/"+createdSite["id"].(string), map[string]any{
		"enabled": false, "toggle_only": true, "auto_reload": false,
	})
	if code != 200 || disRes["site"].(map[string]any)["enabled"] != false {
		t.Fatalf("disable site failed: %d %v", code, disRes)
	}
	disID := disRes["site"].(map[string]any)["id"].(string)
	code, enRes := env.doJSON(t, http.MethodPut, "/api/caddy/sites/"+disID, map[string]any{
		"enabled": true, "toggle_only": true, "auto_reload": false,
	})
	if code != 200 || enRes["site"].(map[string]any)["enabled"] != true {
		t.Fatalf("re-enable site failed: %d %v", code, enRes)
	}

	// 5. Update Global Options
	code, globRes := env.doJSON(t, http.MethodPut, "/api/caddy/global", map[string]any{
		"mode": "form",
		"options": map[string]any{
			"email":      "ops@example.com",
			"auto_https": "disable_certs",
			"http_port":  "8080",
			"debug":      true,
		},
		"auto_reload": false,
	})
	if code != 200 {
		t.Fatalf("update global options failed: %d %v", code, globRes)
	}
	newGlob := globRes["global_options"].(map[string]any)["options"].(map[string]any)
	if newGlob["email"] != "ops@example.com" || newGlob["debug"] != true {
		t.Fatalf("unexpected global options after save: %v", newGlob)
	}

	// 6. Delete + Snapshot Rollback
	enID := enRes["site"].(map[string]any)["id"].(string)
	code, _ = env.doJSON(t, http.MethodDelete, "/api/caddy/sites/"+enID+"?auto_reload=false", nil)
	if code != 200 {
		t.Fatalf("delete site failed: %d", code)
	}
	_, snapsRes := env.doJSON(t, http.MethodGet, "/api/caddy/snapshots", nil)
	snaps := snapsRes["snapshots"].([]any)
	if len(snaps) < 2 {
		t.Fatalf("expected snapshots to be recorded, got %d", len(snaps))
	}
	latestID := int64(snaps[0].(map[string]any)["id"].(float64))
	code, rbRes := env.doJSON(t, http.MethodPost, "/api/caddy/snapshots/"+strconvFormat(latestID)+"/rollback", map[string]any{"auto_reload": false})
	if code != 200 || int(rbRes["restored_sites"].(float64)) != 3 {
		t.Fatalf("rollback failed: %d %v", code, rbRes)
	}

	// 7. Enforce sudo read-only guard on all write endpoints
	origPerm := service.CaddyPermissionFunc
	t.Cleanup(func() { service.CaddyPermissionFunc = origPerm })
	service.CaddyPermissionFunc = func(p string, ctx *sudo.Context) map[string]any {
		return map[string]any{"can_write": false, "requires_sudo": true, "sudo_active": false, "write_error": "需要 sudo 提权"}
	}
	if c, _ := env.doJSON(t, http.MethodGet, "/api/caddy/sites", nil); c != 200 {
		t.Fatalf("read should still work without sudo, got %d", c)
	}
	if c, _ := env.doJSON(t, http.MethodPost, "/api/caddy/validate", map[string]any{}); c != 200 {
		t.Fatalf("validate should still work without sudo, got %d", c)
	}
	if c, _ := env.doJSON(t, http.MethodPost, "/api/caddy/sites", map[string]any{"domains": []string{"x.com"}}); c != 403 {
		t.Fatalf("create site without sudo must return 403, got %d", c)
	}
	if c, _ := env.doJSON(t, http.MethodPut, "/api/caddy/global", map[string]any{"mode": "form", "options": map[string]any{"debug": true}}); c != 403 {
		t.Fatalf("update global without sudo must return 403, got %d", c)
	}
	if c, _ := env.doJSON(t, http.MethodPut, "/api/caddy/raw", map[string]any{"content": ":80 {\n\trespond ok\n}\n"}); c != 403 {
		t.Fatalf("raw save without sudo must return 403, got %d", c)
	}
	if c, _ := env.doJSON(t, http.MethodPost, "/api/caddy/apply", map[string]any{}); c != 403 {
		t.Fatalf("apply without sudo must return 403, got %d", c)
	}
}

func strconvFormat(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestFileManagerCRUDAndZipSlipProtection(t *testing.T) {
	env := newTestEnv(t)
	env.setupAndLogin(t)

	work := filepath.Join(env.tmpDir, "workspace")
	_ = os.MkdirAll(work, 0o755)

	if c, _ := env.doJSON(t, http.MethodPost, "/api/files/create", map[string]any{"parent": work, "name": "sub", "is_dir": true}); c != 200 {
		t.Fatalf("mkdir failed: %d", c)
	}
	if c, _ := env.doJSON(t, http.MethodPost, "/api/files/create", map[string]any{"parent": work, "name": "hello.txt", "is_dir": false}); c != 200 {
		t.Fatalf("create file failed: %d", c)
	}
	fpath := filepath.Join(work, "hello.txt")
	if c, _ := env.doJSON(t, http.MethodPost, "/api/files/write", map[string]any{"path": fpath, "content": "Hello Star Panel Go!"}); c != 200 {
		t.Fatalf("write failed: %d", c)
	}
	_, readRes := env.doJSON(t, http.MethodGet, "/api/files/read?path="+fpath, nil)
	if readRes["content"] != "Hello Star Panel Go!" {
		t.Fatalf("unexpected file content: %v", readRes)
	}
	if c, _ := env.doJSON(t, http.MethodPost, "/api/files/rename", map[string]any{"path": fpath, "new_name": "greet.txt"}); c != 200 {
		t.Fatalf("rename failed: %d", c)
	}
	newPath := filepath.Join(work, "greet.txt")
	if c, _ := env.doJSON(t, http.MethodPost, "/api/files/compress", map[string]any{"paths": []string{newPath}, "archive_name": "pack.zip", "format": "zip"}); c != 200 {
		t.Fatalf("compress failed: %d", c)
	}

	// Craft ZipSlip archive
	evilZip := filepath.Join(work, "evil.zip")
	f, _ := os.Create(evilZip)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("../../outside.txt")
	_, _ = w.Write([]byte("blocked"))
	_ = zw.Close()
	_ = f.Close()

	c, errBody := env.doJSON(t, http.MethodPost, "/api/files/extract", map[string]any{"path": evilZip, "dest_dir": filepath.Join(work, "sub")})
	if c != 400 || !strings.Contains(strings.ToLower(errBody["detail"].(string)), "traversal") {
		t.Fatalf("expected ZipSlip 400 error, got %d %v", c, errBody)
	}
	if c, _ := env.doJSON(t, http.MethodPost, "/api/files/delete", map[string]any{"paths": []string{newPath}}); c != 200 {
		t.Fatalf("delete failed: %d", c)
	}
}

func TestSystemContainersSystemdPackagesAndNetworkClassification(t *testing.T) {
	env := newTestEnv(t)
	env.setupAndLogin(t)

	if c, ov := env.doJSON(t, http.MethodGet, "/api/system/overview", nil); c != 200 || ov["host"] == nil {
		t.Fatalf("overview failed: %d %v", c, ov)
	}
	if c, netRes := env.doJSON(t, http.MethodGet, "/api/system/network", nil); c != 200 || len(netRes["interfaces"].([]any)) == 0 {
		t.Fatalf("network failed: %d %v", c, netRes)
	}

	if service.ClassifyInterface("enp1s0") != "physical" {
		t.Fatal("enp1s0 should be physical")
	}
	if service.ClassifyInterface("br-972ead9cbc63") != "virtual" {
		t.Fatal("br-* should be virtual")
	}
	if service.ClassifyInterface("veth84c5c69") != "virtual" {
		t.Fatal("veth* should be virtual")
	}
	if service.ClassifyInterface("docker0") != "virtual" {
		t.Fatal("docker0 should be virtual")
	}
	if service.ClassifyInterface("lo") != "loopback" {
		t.Fatal("lo should be loopback")
	}
	if service.ClassifyInterface("tailscale0") != "tunnel" {
		t.Fatal("tailscale0 should be tunnel")
	}

	_, cont := env.doJSON(t, http.MethodGet, "/api/containers", nil)
	if len(cont["runtimes"].([]any)) != 2 {
		t.Fatalf("expected 2 runtimes (docker, podman), got %v", cont["runtimes"])
	}
	if c, _ := env.doJSON(t, http.MethodGet, "/api/systemd/units", nil); c != 200 {
		t.Fatalf("systemd units failed: %d", c)
	}
	if c, _ := env.doJSON(t, http.MethodGet, "/api/packages", nil); c != 200 {
		t.Fatalf("packages failed: %d", c)
	}
	if c, _ := env.doJSON(t, http.MethodGet, "/api/cron", nil); c != 200 {
		t.Fatalf("cron failed: %d", c)
	}
	_, aud := env.doJSON(t, http.MethodGet, "/api/system/audit", nil)
	if len(aud["logs"].([]any)) == 0 {
		t.Fatalf("expected non-empty audit logs")
	}
	_ = runtime.GOOS
}

func TestToolsMirrorsDockerProxyDiagnosticsAndSudoGuard(t *testing.T) {
	env := newTestEnv(t)
	env.setupAndLogin(t)

	// Sandbox system file paths so tests never touch host configs
	origPaths := service.DefaultToolsPaths
	origPerm := service.ToolsPermissionFunc
	t.Cleanup(func() {
		service.DefaultToolsPaths = origPaths
		service.ToolsPermissionFunc = origPerm
	})

	sysRoot := filepath.Join(env.tmpDir, "fake_etc")
	_ = os.MkdirAll(filepath.Join(sysRoot, "docker"), 0o755)
	_ = os.MkdirAll(filepath.Join(sysRoot, "systemd"), 0o755)
	_ = os.MkdirAll(filepath.Join(sysRoot, "profile.d"), 0o755)

	daemonPath := filepath.Join(sysRoot, "docker", "daemon.json")
	_ = os.WriteFile(daemonPath, []byte(`{"log-driver": "json-file", "storage-driver": "overlay2"}`+"\n"), 0o644)
	hostsPath := filepath.Join(sysRoot, "hosts")
	_ = os.WriteFile(hostsPath, []byte("127.0.0.1 localhost\n"), 0o644)

	service.DefaultToolsPaths = service.ToolsPaths{
		PacmanMirrorlist: filepath.Join(sysRoot, "mirrorlist"),
		AptSourcesList:   filepath.Join(sysRoot, "sources.list"),
		AptSourcesDir:    filepath.Join(sysRoot, "sources.list.d"),
		YumReposDir:      filepath.Join(sysRoot, "yum.repos.d"),
		ZypperReposDir:   filepath.Join(sysRoot, "zypper.repos.d"),
		DockerProxyDrop:  filepath.Join(sysRoot, "systemd", "http-proxy.conf"),
		DockerDaemonJSON: daemonPath,
		SystemProxyFile:  filepath.Join(sysRoot, "profile.d", "star-panel-proxy.sh"),
		HostsFile:        hostsPath,
		ResolvConf:       filepath.Join(sysRoot, "resolv.conf"),
		SysctlSwapFile:   filepath.Join(sysRoot, "99-star-panel-swap.conf"),
	}

	// 1. Sudo guard returns 403 on system mutations when sudo inactive
	service.ToolsPermissionFunc = func(ctx *sudo.Context) bool { return false }
	if c, _ := env.doJSON(t, http.MethodPut, "/api/tools/docker/proxy", map[string]any{"http_proxy": "http://127.0.0.1:7890"}); c != 403 {
		t.Fatalf("expected 403 for docker proxy without sudo, got %d", c)
	}
	if c, _ := env.doJSON(t, http.MethodPut, "/api/tools/docker/mirrors", map[string]any{"registry_mirrors": []string{"https://docker.1ms.run"}}); c != 403 {
		t.Fatalf("expected 403 for docker mirrors without sudo, got %d", c)
	}
	if c, _ := env.doJSON(t, http.MethodPut, "/api/tools/proxy", map[string]any{"scope": "system", "enabled": true, "http_proxy": "http://127.0.0.1:7890"}); c != 403 {
		t.Fatalf("expected 403 for system proxy without sudo, got %d", c)
	}
	if c, _ := env.doJSON(t, http.MethodPut, "/api/tools/system/hosts", map[string]any{"content": "127.0.0.1 localhost\n"}); c != 403 {
		t.Fatalf("expected 403 for hosts save without sudo, got %d", c)
	}

	// Read endpoints still succeed without sudo
	if c, mRes := env.doJSON(t, http.MethodGet, "/api/tools/mirrors", nil); c != 200 || mRes["languages"] == nil {
		t.Fatalf("GET /api/tools/mirrors failed: %d %v", c, mRes)
	}

	// 2. Enable permission and verify Docker daemon proxy + daemon.json preservation + clear
	service.ToolsPermissionFunc = func(ctx *sudo.Context) bool { return true }

	if c, res := env.doJSON(t, http.MethodPut, "/api/tools/docker/proxy", map[string]any{
		"http_proxy":  "http://127.0.0.1:7890",
		"https_proxy": "http://127.0.0.1:7890",
		"no_proxy":    "localhost,127.0.0.1",
	}); c != 200 || res["ok"] != true {
		t.Fatalf("save docker proxy failed: %d %v", c, res)
	}
	_, dState := env.doJSON(t, http.MethodGet, "/api/tools/docker", nil)
	dp := dState["daemon_proxy"].(map[string]any)
	if dp["http_proxy"] != "http://127.0.0.1:7890" || dp["https_proxy"] != "http://127.0.0.1:7890" {
		t.Fatalf("unexpected parsed docker proxy: %v", dp)
	}

	// Clear Docker proxy removes drop-in file
	if c, res := env.doJSON(t, http.MethodPut, "/api/tools/docker/proxy", map[string]any{}); c != 200 || res["cleared"] != true {
		t.Fatalf("clear docker proxy failed: %d %v", c, res)
	}
	if _, err := os.Stat(service.DefaultToolsPaths.DockerProxyDrop); !os.IsNotExist(err) {
		t.Fatalf("expected docker proxy drop-in to be deleted")
	}

	// Save Docker mirrors while preserving existing daemon.json keys
	if c, res := env.doJSON(t, http.MethodPut, "/api/tools/docker/mirrors", map[string]any{
		"registry_mirrors":    []string{"https://docker.1ms.run", "https://docker.xuanyuan.me"},
		"insecure_registries": []string{"192.168.1.10:5000"},
	}); c != 200 || res["ok"] != true {
		t.Fatalf("save docker mirrors failed: %d %v", c, res)
	}
	rawDaemon, _ := os.ReadFile(daemonPath)
	if !strings.Contains(string(rawDaemon), `"storage-driver": "overlay2"`) || !strings.Contains(string(rawDaemon), `"https://docker.1ms.run"`) {
		t.Fatalf("daemon.json did not preserve existing keys or add mirrors: %s", string(rawDaemon))
	}

	// 3. System proxy save & parse
	if c, res := env.doJSON(t, http.MethodPut, "/api/tools/proxy", map[string]any{
		"scope":       "system",
		"enabled":     true,
		"http_proxy":  "http://127.0.0.1:7890",
		"https_proxy": "http://127.0.0.1:7890",
		"all_proxy":   "socks5://127.0.0.1:7891",
		"no_proxy":    "localhost,127.0.0.1",
	}); c != 200 || res["ok"] != true {
		t.Fatalf("save system proxy failed: %d %v", c, res)
	}
	_, pState := env.doJSON(t, http.MethodGet, "/api/tools/proxy", nil)
	sp := pState["system_profile"].(map[string]any)
	if sp["all_proxy"] != "socks5://127.0.0.1:7891" {
		t.Fatalf("unexpected parsed system proxy: %v", sp)
	}

	// 4. Hosts save + backup + GET /api/tools/system
	if c, res := env.doJSON(t, http.MethodPut, "/api/tools/system/hosts", map[string]any{
		"content": "127.0.0.1 localhost\n10.0.0.5 app.internal\n",
	}); c != 200 || res["ok"] != true {
		t.Fatalf("save hosts failed: %d %v", c, res)
	}
	_, sysRes := env.doJSON(t, http.MethodGet, "/api/tools/system", nil)
	hostsObj := sysRes["hosts"].(map[string]any)
	if !strings.Contains(hostsObj["content"].(string), "app.internal") {
		t.Fatalf("hosts content not saved: %v", hostsObj)
	}

	// 5. Network TCP diagnostic & HTTP connectivity test against local httptest server
	u, _ := url.Parse(env.ts.URL)
	if c, tcpRes := env.doJSON(t, http.MethodPost, "/api/tools/network/diagnose", map[string]any{
		"mode":   "tcp",
		"target": u.Host,
	}); c != 200 || tcpRes["ok"] != true {
		t.Fatalf("TCP diagnose failed: %d %v", c, tcpRes)
	}
	if c, ptRes := env.doJSON(t, http.MethodPost, "/api/tools/proxy/test", map[string]any{
		"proxy_url":  "",
		"target_url": env.ts.URL + "/api/health",
	}); c != 200 || ptRes["ok"] != true {
		t.Fatalf("proxy/http test failed: %d %v", c, ptRes)
	}
}
