package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/scrypt"

	"github.com/staredge-studio/star-panel/internal/config"
	"github.com/staredge-studio/star-panel/internal/database"
	"github.com/staredge-studio/star-panel/internal/sudo"
)

const SessionCookieName = "star_panel_session"

// AuthUser represents an authenticated user session attached to a request.
type AuthUser struct {
	SessionID   string
	UserID      *int64
	Username    string
	DisplayName string
	Email       string
	AvatarURL   string
	AuthMethod  string
	IPAddress   string
}

// LocalUser represents a row in the users table.
type LocalUser struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	PasswordHash string `json:"-"`
	DisplayName  string `json:"display_name"`
	Email        string `json:"email"`
	Role         string `json:"role"`
}

// SessionInfo is returned on login/setup.
type SessionInfo struct {
	ID          string  `json:"id"`
	Username    string  `json:"username"`
	DisplayName string  `json:"display_name"`
	Email       string  `json:"email"`
	AvatarURL   string  `json:"avatar_url"`
	AuthMethod  string  `json:"auth_method"`
	ExpiresAt   float64 `json:"expires_at"`
}

// ActiveSession is returned by GET /api/auth/sessions.
type ActiveSession struct {
	ID          string  `json:"id"`
	Username    string  `json:"username"`
	DisplayName string  `json:"display_name"`
	Email       string  `json:"email"`
	AuthMethod  string  `json:"auth_method"`
	IPAddress   string  `json:"ip_address"`
	UserAgent   string  `json:"user_agent"`
	CreatedAt   float64 `json:"created_at"`
	LastSeenAt  float64 `json:"last_seen_at"`
	ExpiresAt   float64 `json:"expires_at"`
	IsCurrent   bool    `json:"is_current"`
}

// HashPassword produces `scrypt$<salt_b64>$<dk_b64>` compatible with Python hashlib.scrypt(n=16384, r=8, p=1, dklen=32).
func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	dk, err := scrypt.Key([]byte(password), salt, 16384, 8, 1, 32)
	if err != nil {
		return "", err
	}
	return "scrypt$" + base64.StdEncoding.EncodeToString(salt) + "$" + base64.StdEncoding.EncodeToString(dk), nil
}

// VerifyPassword verifies a plaintext password against a stored scrypt hash.
func VerifyPassword(password, storedHash string) bool {
	parts := strings.SplitN(storedHash, "$", 3)
	if len(parts) != 3 || parts[0] != "scrypt" {
		return false
	}
	salt, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	expected, err := base64.StdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	actual, err := scrypt.Key([]byte(password), salt, 16384, 8, 1, len(expected))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func hashToken(token string, masterKey []byte) string {
	mac := hmac.New(sha256.New, masterKey)
	mac.Write([]byte(token))
	return hex.EncodeToString(mac.Sum(nil))
}

func randomURLSafe(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func nowSeconds() float64 {
	return float64(time.Now().UnixNano()) / 1e9
}

// HasAnyLocalUser checks whether at least one active admin user exists.
func HasAnyLocalUser(db *database.Database) bool {
	var c int
	if err := db.SQL().QueryRow("SELECT COUNT(*) FROM users WHERE is_active = 1").Scan(&c); err != nil {
		return false
	}
	return c > 0
}

// CreateLocalUser creates a new admin user.
func CreateLocalUser(db *database.Database, username, password, displayName, email string) (*LocalUser, error) {
	now := nowSeconds()
	pwHash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}
	u := strings.TrimSpace(username)
	dn := strings.TrimSpace(displayName)
	if dn == "" {
		dn = u
	}
	em := strings.TrimSpace(email)
	res, err := db.SQL().Exec(
		`INSERT INTO users (username, password_hash, display_name, email, role, is_active, created_at, updated_at)
		 VALUES (?, ?, ?, ?, 'admin', 1, ?, ?)`,
		u, pwHash, dn, em, now, now,
	)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &LocalUser{
		ID:          id,
		Username:    u,
		DisplayName: dn,
		Email:       em,
		Role:        "admin",
	}, nil
}

// UpdateLocalPassword updates the password for a local user.
func UpdateLocalPassword(db *database.Database, username, newPassword string) (bool, error) {
	pwHash, err := HashPassword(newPassword)
	if err != nil {
		return false, err
	}
	res, err := db.SQL().Exec(
		"UPDATE users SET password_hash = ?, updated_at = ? WHERE username = ?",
		pwHash, nowSeconds(), username,
	)
	if err != nil {
		return false, err
	}
	affected, _ := res.RowsAffected()
	return affected > 0, nil
}

// AuthenticateLocalUser checks credentials and returns the user if valid.
func AuthenticateLocalUser(db *database.Database, username, password string) *LocalUser {
	var u LocalUser
	err := db.SQL().QueryRow(
		"SELECT id, username, password_hash, display_name, email, role FROM users WHERE username = ? AND is_active = 1",
		strings.TrimSpace(username),
	).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.DisplayName, &u.Email, &u.Role)
	if err != nil {
		return nil
	}
	if !VerifyPassword(password, u.PasswordHash) {
		return nil
	}
	return &u
}

// VerifyUserCurrentPassword checks the current password of a local user.
func VerifyUserCurrentPassword(db *database.Database, username, currentPassword string) bool {
	var pwHash string
	if err := db.SQL().QueryRow("SELECT password_hash FROM users WHERE username = ?", username).Scan(&pwHash); err != nil {
		return false
	}
	return VerifyPassword(currentPassword, pwHash)
}

// CreateSession inserts a new session row and returns (rawToken, SessionInfo).
func CreateSession(
	db *database.Database,
	username, displayName, email, avatarURL, authMethod string,
	userID *int64,
	ipAddress, userAgent string,
) (string, SessionInfo, error) {
	rawToken := randomURLSafe(48)
	tokHash := hashToken(rawToken, db.MasterKeyBytes())
	sessionID := randomHex(16)
	now := nowSeconds()
	ttlHours := db.GetSettingInt("session_ttl_hours", config.GetSettings().SessionTTLHours)
	if ttlHours <= 0 {
		ttlHours = 24
	}
	expiresAt := now + float64(ttlHours)*3600

	if displayName == "" {
		displayName = username
	}
	if authMethod == "" {
		authMethod = "local"
	}
	if len(userAgent) > 300 {
		userAgent = userAgent[:300]
	}

	_, _ = db.SQL().Exec("DELETE FROM sessions WHERE expires_at < ?", now-86400*7)
	_, err := db.SQL().Exec(
		`INSERT INTO sessions (
			id, token_hash, user_id, username, display_name, email, avatar_url,
			auth_method, ip_address, user_agent, created_at, last_seen_at, expires_at, revoked
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)`,
		sessionID, tokHash, userID, username, displayName, email, avatarURL,
		authMethod, ipAddress, userAgent, now, now, expiresAt,
	)
	if err != nil {
		return "", SessionInfo{}, err
	}
	return rawToken, SessionInfo{
		ID:          sessionID,
		Username:    username,
		DisplayName: displayName,
		Email:       email,
		AvatarURL:   avatarURL,
		AuthMethod:  authMethod,
		ExpiresAt:   expiresAt,
	}, nil
}

// ResolveSessionToken validates a raw session token and returns the AuthUser.
func ResolveSessionToken(db *database.Database, rawToken string) *AuthUser {
	if rawToken == "" {
		return nil
	}
	tokHash := hashToken(rawToken, db.MasterKeyBytes())
	now := nowSeconds()

	var (
		u        AuthUser
		uid      sql.NullInt64
		lastSeen float64
	)
	err := db.SQL().QueryRow(
		`SELECT id, user_id, username, display_name, email, avatar_url, auth_method, ip_address, last_seen_at
		 FROM sessions WHERE token_hash = ? AND revoked = 0 AND expires_at > ?`,
		tokHash, now,
	).Scan(&u.SessionID, &uid, &u.Username, &u.DisplayName, &u.Email, &u.AvatarURL, &u.AuthMethod, &u.IPAddress, &lastSeen)
	if err != nil {
		return nil
	}
	if uid.Valid {
		v := uid.Int64
		u.UserID = &v
	}
	if now-lastSeen > 60 {
		_, _ = db.SQL().Exec("UPDATE sessions SET last_seen_at = ? WHERE id = ?", now, u.SessionID)
	}
	return &u
}

// RevokeSessionByID revokes a session and clears any in-RAM sudo credentials for it.
func RevokeSessionByID(db *database.Database, sessionID string) bool {
	sudo.DisableForSession(sessionID)
	res, err := db.SQL().Exec("UPDATE sessions SET revoked = 1 WHERE id = ?", sessionID)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n > 0
}

// ListActiveSessions lists all non-revoked, unexpired sessions.
func ListActiveSessions(db *database.Database, currentSessionID string) []ActiveSession {
	out := make([]ActiveSession, 0)
	rows, err := db.SQL().Query(
		`SELECT id, username, display_name, email, auth_method, ip_address, user_agent, created_at, last_seen_at, expires_at
		 FROM sessions WHERE revoked = 0 AND expires_at > ? ORDER BY last_seen_at DESC`,
		nowSeconds(),
	)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var s ActiveSession
		if err := rows.Scan(&s.ID, &s.Username, &s.DisplayName, &s.Email, &s.AuthMethod, &s.IPAddress, &s.UserAgent, &s.CreatedAt, &s.LastSeenAt, &s.ExpiresAt); err == nil {
			s.IsCurrent = s.ID == currentSessionID
			out = append(out, s)
		}
	}
	return out
}

// GetClientIP extracts client IP from forwarded headers or RemoteAddr.
func GetClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return strings.TrimSpace(strings.Split(xff, ",")[0])
	}
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return strings.TrimSpace(xri)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func extractBearer(authHeader string) string {
	if authHeader == "" {
		return ""
	}
	parts := strings.SplitN(authHeader, " ", 2)
	if len(parts) == 2 && strings.EqualFold(parts[0], "bearer") {
		return strings.TrimSpace(parts[1])
	}
	return ""
}

// ExtractOptionalUser resolves the authenticated user from Bearer header, session cookie, or query token.
func ExtractOptionalUser(r *http.Request, db *database.Database) *AuthUser {
	token := extractBearer(r.Header.Get("Authorization"))
	if token == "" {
		if c, err := r.Cookie(SessionCookieName); err == nil {
			token = c.Value
		}
	}
	if token == "" {
		token = r.URL.Query().Get("token")
	}
	u := ResolveSessionToken(db, token)
	if u != nil {
		u.IPAddress = GetClientIP(r)
	}
	return u
}

// SetSessionCookie writes the HttpOnly session cookie onto w.
func SetSessionCookie(w http.ResponseWriter, r *http.Request, db *database.Database, token string) {
	ttlHours := db.GetSettingInt("session_ttl_hours", config.GetSettings().SessionTTLHours)
	if ttlHours <= 0 {
		ttlHours = 24
	}
	isHTTPS := config.GetSettings().CookieSecure ||
		strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") ||
		r.TLS != nil
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   ttlHours * 3600,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS,
	})
}

// ClearSessionCookie deletes the session cookie.
func ClearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}
