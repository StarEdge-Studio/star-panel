package config

import (
	"bufio"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// Settings mirrors Python's pydantic Settings (env prefix STAR_PANEL_ + .env).
type Settings struct {
	Host            string
	Port            int
	DataDir         string
	DevCORS         bool
	CookieSecure    bool
	SessionTTLHours int

	// Optional environment overrides for OIDC
	OIDCEnabled      *bool
	OIDCProviderName *string
	OIDCIssuerURL    *string
	OIDCClientID     *string
	OIDCClientSecret *string
	OIDCScopes       *string

	// Optional environment overrides for integrations
	CaddyAdminURL   *string
	CaddySitesDir   *string
	CaddyMainConfig *string
	CaddyBinary     *string
	DockerHost      *string
	PodmanHost      *string
	BaseURL         *string
}

// ConfigureOptions holds explicit CLI/test overrides.
type ConfigureOptions struct {
	Host            *string
	Port            *int
	DataDir         *string
	DevCORS         *bool
	CookieSecure    *bool
	SessionTTLHours *int
}

// SecretSettingKeys are encrypted at rest in SQLite settings table.
var SecretSettingKeys = map[string]bool{
	"oidc_client_secret": true,
}

// DefaultRuntimeSettings returns a fresh copy of default panel runtime settings.
func DefaultRuntimeSettings() map[string]any {
	caddyMain := ""
	if runtime.GOOS != "windows" {
		caddyMain = "/etc/caddy/Caddyfile"
	}
	return map[string]any{
		"panel_title":               "Star Panel",
		"base_url":                  "",
		"auto_sudo_on_enter":        false,
		"session_ttl_hours":         24,
		"allow_local_login":         true,
		"caddy_admin_url":           "http://127.0.0.1:2019",
		"caddy_sites_dir":           "",
		"caddy_binary":              "caddy",
		"caddy_main_config":         caddyMain,
		"caddy_sync_mode":           "caddyfile",
		"docker_socket":             "",
		"podman_socket":             "",
		"default_container_runtime": "auto",
		"systemd_default_scope":     "system",
		"oidc_enabled":              false,
		"oidc_preset":               "custom",
		"oidc_provider_name":        "SSO / OIDC",
		"oidc_issuer_url":           "",
		"oidc_client_id":            "",
		"oidc_client_secret":        "",
		"oidc_scopes":               "openid profile email",
		"oidc_redirect_uri":         "",
		"oidc_groups_claim":         "groups",
		"oidc_allowed_emails":       []string{},
		"oidc_allowed_domains":      []string{},
		"oidc_allowed_groups":       []string{},
		"oidc_auto_redirect":        false,
	}
}

// AppRootDir resolves the Star Panel program directory regardless of working directory.
func AppRootDir() string {
	if exe, err := os.Executable(); err == nil && exe != "" {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		exeDir := filepath.Dir(exe)
		lowExe := strings.ToLower(exe)
		isTempBuild := strings.Contains(lowExe, "go-build") ||
			strings.HasSuffix(lowExe, ".test") ||
			strings.HasSuffix(lowExe, ".test.exe")
		if !isTempBuild {
			return exeDir
		}
	}

	if cwd, err := os.Getwd(); err == nil {
		cur := cwd
		for {
			if _, err := os.Stat(filepath.Join(cur, "go.mod")); err == nil {
				return cur
			}
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
		return cwd
	}
	return "."
}

// ExpandPath expands leading "~" and resolves to an absolute path.
func ExpandPath(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if s == "~" || strings.HasPrefix(s, "~/") || strings.HasPrefix(s, "~\\") {
		if home, err := os.UserHomeDir(); err == nil {
			if s == "~" {
				s = home
			} else {
				s = filepath.Join(home, s[2:])
			}
		}
	}
	if abs, err := filepath.Abs(s); err == nil {
		return abs
	}
	return s
}

// DefaultDataDir returns STAR_PANEL_DATA_DIR if set, otherwise <program_dir>/data.
func DefaultDataDir() string {
	if envDir := strings.TrimSpace(os.Getenv("STAR_PANEL_DATA_DIR")); envDir != "" {
		return ExpandPath(envDir)
	}
	return filepath.Join(AppRootDir(), "data")
}

// EnsureDirs creates the data directory if needed.
func (s *Settings) EnsureDirs() error {
	return os.MkdirAll(s.DataDir, 0o755)
}

func loadDotEnv() {
	candidates := []string{".env", filepath.Join(AppRootDir(), ".env")}
	seen := map[string]bool{}
	for _, p := range candidates {
		abs, err := filepath.Abs(p)
		if err != nil || seen[abs] {
			continue
		}
		seen[abs] = true
		f, err := os.Open(abs)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			k = strings.TrimSpace(k)
			v = strings.TrimSpace(v)
			if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
				v = v[1 : len(v)-1]
			}
			if k != "" && os.Getenv(k) == "" {
				_ = os.Setenv(k, v)
			}
		}
		_ = f.Close()
	}
}

func envStringPtr(key string) *string {
	v, ok := os.LookupEnv(key)
	if !ok {
		return nil
	}
	return &v
}

func envBoolPtr(key string) *bool {
	v, ok := os.LookupEnv(key)
	if !ok {
		return nil
	}
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		low := strings.ToLower(strings.TrimSpace(v))
		b = low == "1" || low == "yes" || low == "on"
	}
	return &b
}

func loadSettings(opts *ConfigureOptions) *Settings {
	loadDotEnv()

	s := &Settings{
		Host:            "0.0.0.0",
		Port:            8090,
		DataDir:         DefaultDataDir(),
		DevCORS:         false,
		CookieSecure:    false,
		SessionTTLHours: 24,

		OIDCEnabled:      envBoolPtr("STAR_PANEL_OIDC_ENABLED"),
		OIDCProviderName: envStringPtr("STAR_PANEL_OIDC_PROVIDER_NAME"),
		OIDCIssuerURL:    envStringPtr("STAR_PANEL_OIDC_ISSUER_URL"),
		OIDCClientID:     envStringPtr("STAR_PANEL_OIDC_CLIENT_ID"),
		OIDCClientSecret: envStringPtr("STAR_PANEL_OIDC_CLIENT_SECRET"),
		OIDCScopes:       envStringPtr("STAR_PANEL_OIDC_SCOPES"),

		CaddyAdminURL:   envStringPtr("STAR_PANEL_CADDY_ADMIN_URL"),
		CaddySitesDir:   envStringPtr("STAR_PANEL_CADDY_SITES_DIR"),
		CaddyMainConfig: envStringPtr("STAR_PANEL_CADDY_MAIN_CONFIG"),
		CaddyBinary:     envStringPtr("STAR_PANEL_CADDY_BINARY"),
		DockerHost:      envStringPtr("STAR_PANEL_DOCKER_HOST"),
		PodmanHost:      envStringPtr("STAR_PANEL_PODMAN_HOST"),
		BaseURL:         envStringPtr("STAR_PANEL_BASE_URL"),
	}

	if v := strings.TrimSpace(os.Getenv("STAR_PANEL_HOST")); v != "" {
		s.Host = v
	}
	if v := strings.TrimSpace(os.Getenv("STAR_PANEL_PORT")); v != "" {
		if p, err := strconv.Atoi(v); err == nil && p > 0 {
			s.Port = p
		}
	}
	if b := envBoolPtr("STAR_PANEL_DEV_CORS"); b != nil {
		s.DevCORS = *b
	}
	if b := envBoolPtr("STAR_PANEL_COOKIE_SECURE"); b != nil {
		s.CookieSecure = *b
	}
	if v := strings.TrimSpace(os.Getenv("STAR_PANEL_SESSION_TTL_HOURS")); v != "" {
		if h, err := strconv.Atoi(v); err == nil && h > 0 {
			s.SessionTTLHours = h
		}
	}

	if opts != nil {
		if opts.Host != nil && *opts.Host != "" {
			s.Host = *opts.Host
		}
		if opts.Port != nil && *opts.Port > 0 {
			s.Port = *opts.Port
		}
		if opts.DataDir != nil && strings.TrimSpace(*opts.DataDir) != "" {
			s.DataDir = ExpandPath(*opts.DataDir)
		}
		if opts.DevCORS != nil {
			s.DevCORS = *opts.DevCORS
		}
		if opts.CookieSecure != nil {
			s.CookieSecure = *opts.CookieSecure
		}
		if opts.SessionTTLHours != nil && *opts.SessionTTLHours > 0 {
			s.SessionTTLHours = *opts.SessionTTLHours
		}
	}

	_ = s.EnsureDirs()
	return s
}

var (
	settingsMu sync.RWMutex
	globalCfg  *Settings
)

// GetSettings returns the singleton Settings instance.
func GetSettings() *Settings {
	settingsMu.RLock()
	cfg := globalCfg
	settingsMu.RUnlock()
	if cfg != nil {
		return cfg
	}

	settingsMu.Lock()
	defer settingsMu.Unlock()
	if globalCfg == nil {
		globalCfg = loadSettings(nil)
	}
	return globalCfg
}

// ConfigureSettings initializes or replaces the singleton Settings instance.
func ConfigureSettings(opts ConfigureOptions) *Settings {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	globalCfg = loadSettings(&opts)
	return globalCfg
}
