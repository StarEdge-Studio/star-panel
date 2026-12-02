package database

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"github.com/staredge-studio/star-panel/internal/config"
)

// Database manages SQLite persistence, Fernet encryption, runtime settings, and audit logs.
type Database struct {
	DataDir   string
	DBPath    string
	KeyPath   string
	masterKey []byte
	fernet    *fernetCipher
	sqlDB     *sql.DB
	mu        sync.RWMutex
}

// Open initializes or opens the Star Panel SQLite database inside dataDir.
func Open(dataDir string) (*Database, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}

	dbPath := filepath.Join(dataDir, "star-panel.db")
	keyPath := filepath.Join(dataDir, ".secret.key")

	masterKey, fernet, err := initFernet(keyPath)
	if err != nil {
		return nil, err
	}

	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(30000)", filepath.ToSlash(dbPath))
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// SQLite works best with a single writer connection in WAL mode
	sqlDB.SetMaxOpenConns(1)

	d := &Database{
		DataDir:   dataDir,
		DBPath:    dbPath,
		KeyPath:   keyPath,
		masterKey: masterKey,
		fernet:    fernet,
		sqlDB:     sqlDB,
	}

	if err := d.initSchema(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	if err := d.seedDefaults(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return d, nil
}

func initFernet(keyPath string) ([]byte, *fernetCipher, error) {
	if raw, err := os.ReadFile(keyPath); err == nil {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) > 0 {
			f, ferr := newFernetCipher(trimmed)
			if ferr == nil {
				return trimmed, f, nil
			}
		}
	}
	key, err := generateFernetKey()
	if err != nil {
		return nil, nil, err
	}
	if err := os.WriteFile(keyPath, key, 0o600); err != nil {
		return nil, nil, err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(keyPath, 0o600)
	}
	f, err := newFernetCipher(key)
	if err != nil {
		return nil, nil, err
	}
	return key, f, nil
}

// Close closes the underlying SQLite connection.
func (d *Database) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.sqlDB != nil {
		err := d.sqlDB.Close()
		d.sqlDB = nil
		return err
	}
	return nil
}

// SQL returns the underlying *sql.DB handle.
func (d *Database) SQL() *sql.DB {
	return d.sqlDB
}

// MasterKeyBytes returns the Fernet master key bytes (used for session token HMAC).
func (d *Database) MasterKeyBytes() []byte {
	return d.masterKey
}

// EncryptSecret encrypts a secret string with Fernet.
func (d *Database) EncryptSecret(plaintext string) string {
	if plaintext == "" {
		return ""
	}
	tok, err := d.fernet.Encrypt([]byte(plaintext))
	if err != nil {
		return ""
	}
	return tok
}

// DecryptSecret decrypts a Fernet-encrypted secret string.
func (d *Database) DecryptSecret(ciphertext string) string {
	if ciphertext == "" {
		return ""
	}
	plain, err := d.fernet.Decrypt(ciphertext)
	if err != nil {
		return ""
	}
	return string(plain)
}

func (d *Database) initSchema() error {
	schema := `
CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	display_name TEXT NOT NULL DEFAULT '',
	email TEXT NOT NULL DEFAULT '',
	role TEXT NOT NULL DEFAULT 'admin',
	is_active INTEGER NOT NULL DEFAULT 1,
	created_at REAL NOT NULL,
	updated_at REAL NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
	id TEXT PRIMARY KEY,
	token_hash TEXT NOT NULL UNIQUE,
	user_id INTEGER,
	username TEXT NOT NULL,
	display_name TEXT NOT NULL DEFAULT '',
	email TEXT NOT NULL DEFAULT '',
	avatar_url TEXT NOT NULL DEFAULT '',
	auth_method TEXT NOT NULL DEFAULT 'local',
	ip_address TEXT NOT NULL DEFAULT '',
	user_agent TEXT NOT NULL DEFAULT '',
	created_at REAL NOT NULL,
	last_seen_at REAL NOT NULL,
	expires_at REAL NOT NULL,
	revoked INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_sessions_token ON sessions(token_hash);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	is_secret INTEGER NOT NULL DEFAULT 0,
	updated_at REAL NOT NULL
);

CREATE TABLE IF NOT EXISTS audit_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	timestamp REAL NOT NULL,
	actor TEXT NOT NULL,
	auth_method TEXT NOT NULL DEFAULT 'local',
	ip_address TEXT NOT NULL DEFAULT '',
	action TEXT NOT NULL,
	resource TEXT NOT NULL DEFAULT '',
	detail TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'ok'
);
CREATE INDEX IF NOT EXISTS idx_audit_ts ON audit_logs(timestamp DESC);

CREATE TABLE IF NOT EXISTS file_bookmarks (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	path TEXT NOT NULL UNIQUE,
	icon TEXT NOT NULL DEFAULT 'folder',
	created_at REAL NOT NULL
);

CREATE TABLE IF NOT EXISTS terminal_snippets (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	command TEXT NOT NULL,
	category TEXT NOT NULL DEFAULT 'General',
	description TEXT NOT NULL DEFAULT '',
	created_at REAL NOT NULL
);

CREATE TABLE IF NOT EXISTS caddy_sites (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	domains_json TEXT NOT NULL,
	site_type TEXT NOT NULL DEFAULT 'proxy',
	enabled INTEGER NOT NULL DEFAULT 1,
	config_json TEXT NOT NULL,
	caddyfile_content TEXT NOT NULL,
	created_at REAL NOT NULL,
	updated_at REAL NOT NULL
);

CREATE TABLE IF NOT EXISTS caddy_snapshots (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	created_at REAL NOT NULL,
	actor TEXT NOT NULL,
	comment TEXT NOT NULL DEFAULT '',
	caddyfile_bundle TEXT NOT NULL,
	sites_json TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS oidc_states (
	state TEXT PRIMARY KEY,
	nonce TEXT NOT NULL,
	code_verifier TEXT NOT NULL,
	redirect_uri TEXT NOT NULL,
	redirect_after TEXT NOT NULL DEFAULT '/',
	created_at REAL NOT NULL,
	expires_at REAL NOT NULL
);
`
	_, err := d.sqlDB.Exec(schema)
	return err
}

func (d *Database) seedDefaults() error {
	now := float64(time.Now().UnixNano()) / 1e9

	var snippetCount int
	if err := d.sqlDB.QueryRow("SELECT COUNT(*) FROM terminal_snippets").Scan(&snippetCount); err == nil && snippetCount == 0 {
		type snip struct{ name, cmd, cat, desc string }
		isWin := runtime.GOOS == "windows"
		defaults := []snip{
			{"Disk Usage", ternary(isWin, "Get-PSDrive -PSProvider FileSystem", "df -h"), "System", "Check mounted filesystem capacity"},
			{"Listening Ports", ternary(isWin, "netstat -ano | findstr LISTENING", "ss -tulpn"), "Network", "Inspect active listening TCP/UDP ports"},
			{"Systemd Failed Units", ternary(isWin, "Get-Service | Where-Object Status -eq Running | Select-Object -First 20", "systemctl --failed"), "Services", "Check failed or active system services"},
			{"Container Status", "docker ps -a 2>/dev/null || podman ps -a", "Containers", "List Docker or Podman containers"},
			{"Recent Journal Errors", ternary(isWin, "Get-EventLog -LogName System -EntryType Error -Newest 15", "journalctl -p err -n 40 --no-pager"), "Logs", "View recent system error logs"},
		}
		for _, s := range defaults {
			_, _ = d.sqlDB.Exec(
				"INSERT INTO terminal_snippets (name, command, category, description, created_at) VALUES (?, ?, ?, ?, ?)",
				s.name, s.cmd, s.cat, s.desc, now,
			)
		}
	}

	var bmCount int
	if err := d.sqlDB.QueryRow("SELECT COUNT(*) FROM file_bookmarks").Scan(&bmCount); err == nil && bmCount == 0 {
		home, _ := os.UserHomeDir()
		type bm struct{ name, path, icon string }
		var defaults []bm
		if runtime.GOOS == "windows" {
			defaults = []bm{
				{"Home", home, "home"},
				{"C: Drive", `C:\`, "hard-drive"},
				{"Star Panel Data", d.DataDir, "sparkles"},
			}
		} else {
			defaults = []bm{
				{"Root", "/", "hard-drive"},
				{"Home", home, "home"},
				{"Config (/etc)", "/etc", "settings"},
				{"Logs (/var/log)", "/var/log", "file-text"},
				{"Apps (/opt)", "/opt", "package"},
				{"Web (/var/www)", "/var/www", "globe"},
			}
		}
		for _, b := range defaults {
			_, _ = d.sqlDB.Exec(
				"INSERT OR IGNORE INTO file_bookmarks (name, path, icon, created_at) VALUES (?, ?, ?, ?)",
				b.name, b.path, b.icon, now,
			)
		}
	}
	return nil
}

func ternary(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

// GetAllSettings merges defaults, SQLite settings, and explicit environment overrides.
func (d *Database) GetAllSettings(includeSecrets bool) map[string]any {
	d.mu.RLock()
	defer d.mu.RUnlock()

	envCfg := config.GetSettings()
	merged := config.DefaultRuntimeSettings()
	merged["session_ttl_hours"] = envCfg.SessionTTLHours
	merged["caddy_sites_dir"] = filepath.Join(d.DataDir, "caddy", "sites.d")

	rows, err := d.sqlDB.Query("SELECT key, value, is_secret FROM settings")
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var k, rawVal string
			var isSecret int
			if err := rows.Scan(&k, &rawVal, &isSecret); err != nil {
				continue
			}
			if isSecret != 0 {
				if includeSecrets {
					merged[k] = d.DecryptSecret(rawVal)
				} else if rawVal != "" {
					merged[k] = "••••••••"
				} else {
					merged[k] = ""
				}
			} else {
				var parsed any
				if err := json.Unmarshal([]byte(rawVal), &parsed); err != nil {
					merged[k] = rawVal
				} else {
					merged[k] = parsed
				}
			}
		}
	}

	if envCfg.OIDCEnabled != nil {
		merged["oidc_enabled"] = *envCfg.OIDCEnabled
	}
	if envCfg.OIDCProviderName != nil {
		merged["oidc_provider_name"] = *envCfg.OIDCProviderName
	}
	if envCfg.OIDCIssuerURL != nil {
		merged["oidc_issuer_url"] = *envCfg.OIDCIssuerURL
	}
	if envCfg.OIDCClientID != nil {
		merged["oidc_client_id"] = *envCfg.OIDCClientID
	}
	if envCfg.OIDCScopes != nil {
		merged["oidc_scopes"] = *envCfg.OIDCScopes
	}
	if envCfg.CaddyAdminURL != nil {
		merged["caddy_admin_url"] = *envCfg.CaddyAdminURL
	}
	if envCfg.CaddySitesDir != nil {
		merged["caddy_sites_dir"] = *envCfg.CaddySitesDir
	}
	if envCfg.CaddyMainConfig != nil {
		merged["caddy_main_config"] = *envCfg.CaddyMainConfig
	}
	if envCfg.CaddyBinary != nil {
		merged["caddy_binary"] = *envCfg.CaddyBinary
	}
	if envCfg.DockerHost != nil {
		merged["docker_socket"] = *envCfg.DockerHost
	}
	if envCfg.PodmanHost != nil {
		merged["podman_socket"] = *envCfg.PodmanHost
	}
	if envCfg.BaseURL != nil {
		merged["base_url"] = *envCfg.BaseURL
	}

	if envCfg.OIDCClientSecret != nil {
		if includeSecrets {
			merged["oidc_client_secret"] = *envCfg.OIDCClientSecret
		} else {
			merged["oidc_client_secret"] = "••••••••"
		}
	}

	if !includeSecrets {
		secretVal := ""
		if envCfg.OIDCClientSecret != nil {
			secretVal = *envCfg.OIDCClientSecret
		} else {
			var rawSecret string
			if err := d.sqlDB.QueryRow("SELECT value FROM settings WHERE key = 'oidc_client_secret'").Scan(&rawSecret); err == nil {
				secretVal = d.DecryptSecret(rawSecret)
			}
		}
		merged["oidc_has_secret"] = secretVal != ""
	}

	return merged
}

// GetSetting retrieves a single setting value.
func (d *Database) GetSetting(key string, fallback any, includeSecret bool) any {
	all := d.GetAllSettings(includeSecret)
	if v, ok := all[key]; ok {
		return v
	}
	return fallback
}

// GetSettingString returns a string setting value.
func (d *Database) GetSettingString(key string, fallback string, includeSecret bool) string {
	v := d.GetSetting(key, fallback, includeSecret)
	if v == nil {
		return fallback
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

// GetSettingBool returns a bool setting value.
func (d *Database) GetSettingBool(key string, fallback bool) bool {
	v := d.GetSetting(key, fallback, false)
	if b, ok := v.(bool); ok {
		return b
	}
	return fallback
}

// GetSettingInt returns an int setting value.
func (d *Database) GetSettingInt(key string, fallback int) int {
	v := d.GetSetting(key, fallback, false)
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return fallback
}

// UpdateSettings persists runtime setting updates into SQLite.
func (d *Database) UpdateSettings(updates map[string]any) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	defaults := config.DefaultRuntimeSettings()
	now := float64(time.Now().UnixNano()) / 1e9

	for key, val := range updates {
		if _, allowed := defaults[key]; !allowed {
			continue
		}
		isSecret := 0
		var stored string
		if config.SecretSettingKeys[key] {
			isSecret = 1
			strVal := ""
			if val != nil {
				strVal = fmt.Sprintf("%v", val)
			}
			if strVal == "••••••••" {
				continue
			}
			stored = d.EncryptSecret(strVal)
		} else {
			b, err := json.Marshal(val)
			if err != nil {
				continue
			}
			stored = string(b)
		}
		_, err := d.sqlDB.Exec(
			`INSERT INTO settings (key, value, is_secret, updated_at)
			 VALUES (?, ?, ?, ?)
			 ON CONFLICT(key) DO UPDATE SET
				value = excluded.value,
				is_secret = excluded.is_secret,
				updated_at = excluded.updated_at`,
			key, stored, isSecret, now,
		)
		if err != nil {
			return err
		}
	}
	return nil
}

// AuditEntry represents a single audit log row.
type AuditEntry struct {
	ID         int64   `json:"id"`
	Timestamp  float64 `json:"timestamp"`
	Actor      string  `json:"actor"`
	AuthMethod string  `json:"auth_method"`
	IPAddress  string  `json:"ip_address"`
	Action     string  `json:"action"`
	Resource   string  `json:"resource"`
	Detail     string  `json:"detail"`
	Status     string  `json:"status"`
}

// RecordAudit writes an audit log entry.
func (d *Database) RecordAudit(actor, authMethod, ipAddress, action, resource, detail, status string) {
	if authMethod == "" {
		authMethod = "local"
	}
	if status == "" {
		status = "ok"
	}
	if len(detail) > 2000 {
		detail = detail[:2000]
	}
	now := float64(time.Now().UnixNano()) / 1e9
	_, _ = d.sqlDB.Exec(
		`INSERT INTO audit_logs (timestamp, actor, auth_method, ip_address, action, resource, detail, status)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		now, actor, authMethod, ipAddress, action, resource, detail, status,
	)
}

// ListAuditLogs queries audit logs with optional substring search.
func (d *Database) ListAuditLogs(limit, offset int, search string) []AuditEntry {
	out := make([]AuditEntry, 0)
	var (
		rows *sql.Rows
		err  error
	)
	if search != "" {
		like := "%" + search + "%"
		rows, err = d.sqlDB.Query(
			`SELECT id, timestamp, actor, auth_method, ip_address, action, resource, detail, status
			 FROM audit_logs
			 WHERE actor LIKE ? OR action LIKE ? OR resource LIKE ? OR detail LIKE ?
			 ORDER BY timestamp DESC LIMIT ? OFFSET ?`,
			like, like, like, like, limit, offset,
		)
	} else {
		rows, err = d.sqlDB.Query(
			`SELECT id, timestamp, actor, auth_method, ip_address, action, resource, detail, status
			 FROM audit_logs ORDER BY timestamp DESC LIMIT ? OFFSET ?`,
			limit, offset,
		)
	}
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.Timestamp, &e.Actor, &e.AuthMethod, &e.IPAddress, &e.Action, &e.Resource, &e.Detail, &e.Status); err == nil {
			out = append(out, e)
		}
	}
	return out
}
