package service

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/staredge-studio/star-panel/internal/database"
)

// OIDCPreset describes a built-in OIDC provider template.
type OIDCPreset struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	IssuerURL   string `json:"issuer_url"`
	Scopes      string `json:"scopes"`
	GroupsClaim string `json:"groups_claim"`
	Notes       string `json:"notes"`
}

// OIDCPresets matches the Python preset catalog 1:1.
var OIDCPresets = []OIDCPreset{
	{
		ID:          "google",
		Name:        "Google Workspace / Accounts",
		IssuerURL:   "https://accounts.google.com",
		Scopes:      "openid profile email",
		GroupsClaim: "groups",
		Notes:       "Create OAuth 2.0 Web Client in Google Cloud Console and add the Redirect URI below.",
	},
	{
		ID:          "authentik",
		Name:        "Authentik",
		IssuerURL:   "https://auth.example.com/application/o/star-panel/",
		Scopes:      "openid profile email groups",
		GroupsClaim: "groups",
		Notes:       "Create an OAuth2/OpenID Provider in Authentik and assign it to an Application.",
	},
	{
		ID:          "authelia",
		Name:        "Authelia",
		IssuerURL:   "https://auth.example.com",
		Scopes:      "openid profile email groups",
		GroupsClaim: "groups",
		Notes:       "Register a client under identity_providers.oidc.clients with authorization_code grant.",
	},
	{
		ID:          "keycloak",
		Name:        "Keycloak",
		IssuerURL:   "https://keycloak.example.com/realms/master",
		Scopes:      "openid profile email roles",
		GroupsClaim: "groups",
		Notes:       "Create a confidential or PKCE OpenID Connect client inside your Keycloak realm.",
	},
	{
		ID:          "pocketid",
		Name:        "Pocket ID",
		IssuerURL:   "https://id.example.com",
		Scopes:      "openid profile email groups",
		GroupsClaim: "groups",
		Notes:       "Passkey-first lightweight OIDC provider; add the callback URL to Allowed Callback URLs.",
	},
	{
		ID:          "zitadel",
		Name:        "Zitadel",
		IssuerURL:   "https://auth.example.com",
		Scopes:      "openid profile email",
		GroupsClaim: "urn:zitadel:iam:org:project:roles",
		Notes:       "Create a Web application with PKCE enabled in your Zitadel project.",
	},
	{
		ID:          "custom",
		Name:        "Custom OpenID Connect",
		IssuerURL:   "",
		Scopes:      "openid profile email",
		GroupsClaim: "groups",
		Notes:       "Any standards-compliant OpenID Connect 1.0 provider supporting /.well-known/openid-configuration.",
	},
}

// OIDCIdentity holds normalized claims returned after OIDC login.
type OIDCIdentity struct {
	Username    string
	DisplayName string
	Email       string
	AvatarURL   string
	Sub         string
}

func NormalizeIssuer(issuerURL string) string {
	return strings.TrimRight(strings.TrimSpace(issuerURL), "/")
}

func randomOIDCToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// GeneratePKCEPair returns (verifier, S256 challenge).
func GeneratePKCEPair() (string, string) {
	verifier := randomOIDCToken(64)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge
}

// DiscoverOIDCProvider fetches /.well-known/openid-configuration.
func DiscoverOIDCProvider(issuerURL string) (map[string]any, error) {
	issuer := NormalizeIssuer(issuerURL)
	if issuer == "" {
		return nil, errors.New("Issuer URL is required")
	}
	if !strings.HasPrefix(issuer, "https://") && !strings.HasPrefix(issuer, "http://") {
		return nil, errors.New("Issuer URL must start with https:// or http://")
	}
	wellKnown := issuer
	if !strings.HasSuffix(issuer, "/.well-known/openid-configuration") {
		wellKnown = issuer + "/.well-known/openid-configuration"
	}

	client := &http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequest(http.MethodGet, wellKnown, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Failed to fetch OIDC discovery document from %s: %w", wellKnown, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Failed to fetch OIDC discovery document from %s: HTTP %d", wellKnown, resp.StatusCode)
	}
	var doc map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return nil, fmt.Errorf("Invalid JSON returned from %s", wellKnown)
	}

	required := []string{"issuer", "authorization_endpoint", "token_endpoint", "jwks_uri"}
	var missing []string
	for _, f := range required {
		if strVal(doc[f]) == "" {
			missing = append(missing, f)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("Discovery document missing required fields: %s", strings.Join(missing, ", "))
	}
	return doc, nil
}

// BuildOIDCAuthorizationRedirect creates PKCE/state/nonce row and returns the IdP authorization URL.
func BuildOIDCAuthorizationRedirect(db *database.Database, redirectURI, redirectAfter string) (string, error) {
	cfg := db.GetAllSettings(true)
	if !boolVal(cfg["oidc_enabled"], false) {
		return "", errors.New("OIDC login is not enabled")
	}
	issuerURL := strings.TrimSpace(strVal(cfg["oidc_issuer_url"]))
	clientID := strings.TrimSpace(strVal(cfg["oidc_client_id"]))
	if issuerURL == "" || clientID == "" {
		return "", errors.New("OIDC Issuer URL and Client ID must be configured")
	}

	doc, err := DiscoverOIDCProvider(issuerURL)
	if err != nil {
		return "", err
	}
	state := randomOIDCToken(32)
	nonce := randomOIDCToken(32)
	verifier, challenge := GeneratePKCEPair()
	now := float64(time.Now().UnixNano()) / 1e9

	_, _ = db.SQL().Exec("DELETE FROM oidc_states WHERE expires_at < ?", now)
	_, err = db.SQL().Exec(
		`INSERT INTO oidc_states (state, nonce, code_verifier, redirect_uri, redirect_after, created_at, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		state, nonce, verifier, redirectURI, redirectAfter, now, now+600,
	)
	if err != nil {
		return "", err
	}

	scopes := strings.TrimSpace(strVal(cfg["oidc_scopes"]))
	if scopes == "" {
		scopes = "openid profile email"
	}

	params := url.Values{}
	params.Set("response_type", "code")
	params.Set("client_id", clientID)
	params.Set("redirect_uri", redirectURI)
	params.Set("scope", scopes)
	params.Set("state", state)
	params.Set("nonce", nonce)
	params.Set("code_challenge", challenge)
	params.Set("code_challenge_method", "S256")

	authEndpoint := strVal(doc["authorization_endpoint"])
	sep := "?"
	if strings.Contains(authEndpoint, "?") {
		sep = "&"
	}
	return authEndpoint + sep + params.Encode(), nil
}

func parseJWKPublicKey(jwk map[string]any) (any, error) {
	kty := strVal(jwk["kty"])
	switch kty {
	case "RSA":
		nBytes, err := base64.RawURLEncoding.DecodeString(strVal(jwk["n"]))
		if err != nil {
			return nil, err
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(strVal(jwk["e"]))
		if err != nil {
			return nil, err
		}
		eInt := 0
		for _, b := range eBytes {
			eInt = (eInt << 8) | int(b)
		}
		return &rsa.PublicKey{
			N: new(big.Int).SetBytes(nBytes),
			E: eInt,
		}, nil
	case "EC":
		var curve elliptic.Curve
		switch strVal(jwk["crv"]) {
		case "P-256":
			curve = elliptic.P256()
		case "P-384":
			curve = elliptic.P384()
		case "P-521":
			curve = elliptic.P521()
		default:
			return nil, fmt.Errorf("unsupported EC curve: %s", strVal(jwk["crv"]))
		}
		xBytes, err := base64.RawURLEncoding.DecodeString(strVal(jwk["x"]))
		if err != nil {
			return nil, err
		}
		yBytes, err := base64.RawURLEncoding.DecodeString(strVal(jwk["y"]))
		if err != nil {
			return nil, err
		}
		return &ecdsa.PublicKey{
			Curve: curve,
			X:     new(big.Int).SetBytes(xBytes),
			Y:     new(big.Int).SetBytes(yBytes),
		}, nil
	case "OKP":
		if strVal(jwk["crv"]) != "Ed25519" {
			return nil, fmt.Errorf("unsupported OKP curve: %s", strVal(jwk["crv"]))
		}
		xBytes, err := base64.RawURLEncoding.DecodeString(strVal(jwk["x"]))
		if err != nil {
			return nil, err
		}
		return ed25519.PublicKey(xBytes), nil
	default:
		return nil, fmt.Errorf("unsupported JWK key type: %s", kty)
	}
}

func verifyOIDCIDToken(idToken string, jwksData map[string]any, expectedIssuer, expectedAudience, expectedNonce string) (map[string]any, error) {
	allowedAlgs := []string{"RS256", "RS384", "RS512", "ES256", "ES384", "ES512", "PS256", "EdDSA"}

	rawKeys, _ := jwksData["keys"].([]any)
	if len(rawKeys) == 0 {
		return nil, errors.New("OIDC provider JWKS contains no keys")
	}

	claims := jwt.MapClaims{}
	token, err := jwt.ParseWithClaims(
		idToken,
		claims,
		func(t *jwt.Token) (any, error) {
			kid := strVal(t.Header["kid"])
			var matched map[string]any
			for _, item := range rawKeys {
				k, ok := item.(map[string]any)
				if !ok {
					continue
				}
				if kid != "" && strVal(k["kid"]) == kid {
					matched = k
					break
				}
			}
			if matched == nil {
				for _, item := range rawKeys {
					k, ok := item.(map[string]any)
					if !ok {
						continue
					}
					use := strVal(k["use"])
					if use == "" || use == "sig" {
						matched = k
						break
					}
				}
			}
			if matched == nil {
				return nil, errors.New("No matching JWK found to verify ID token signature")
			}
			return parseJWKPublicKey(matched)
		},
		jwt.WithValidMethods(allowedAlgs),
		jwt.WithAudience(expectedAudience),
		jwt.WithLeeway(60*time.Second),
	)
	if err != nil || !token.Valid {
		return nil, fmt.Errorf("ID token verification failed: %v", err)
	}

	tokenIss := NormalizeIssuer(strVal(claims["iss"]))
	if tokenIss != NormalizeIssuer(expectedIssuer) {
		return nil, fmt.Errorf("ID token issuer mismatch: got %s, expected %s", tokenIss, NormalizeIssuer(expectedIssuer))
	}
	if expectedNonce != "" && strVal(claims["nonce"]) != expectedNonce {
		return nil, errors.New("ID token nonce mismatch")
	}
	return map[string]any(claims), nil
}

func extractClaimGroups(claims map[string]any, groupsClaim string) map[string]bool {
	out := map[string]bool{}
	raw, ok := claims[groupsClaim]
	if !ok || raw == nil {
		return out
	}
	switch v := raw.(type) {
	case string:
		for _, p := range strings.Split(v, ",") {
			if s := strings.TrimSpace(p); s != "" {
				out[s] = true
			}
		}
	case []any:
		for _, item := range v {
			if s := strings.TrimSpace(strVal(item)); s != "" {
				out[s] = true
			}
		}
	case []string:
		for _, item := range v {
			if s := strings.TrimSpace(item); s != "" {
				out[s] = true
			}
		}
	case map[string]any:
		for k := range v {
			if s := strings.TrimSpace(k); s != "" {
				out[s] = true
			}
		}
	}
	return out
}

// CheckOIDCAccessPolicy enforces allowed emails, domains, and groups.
func CheckOIDCAccessPolicy(cfg map[string]any, claims map[string]any) error {
	allowedEmails := lowerTrimSlice(stringSliceVal(cfg["oidc_allowed_emails"]), "")
	allowedDomains := lowerTrimSlice(stringSliceVal(cfg["oidc_allowed_domains"]), "@")
	allowedGroups := trimSlice(stringSliceVal(cfg["oidc_allowed_groups"]))

	if len(allowedEmails) == 0 && len(allowedDomains) == 0 && len(allowedGroups) == 0 {
		return nil
	}

	email := strings.ToLower(strings.TrimSpace(strVal(claims["email"])))
	emailVerified := true
	if rawVer, exists := claims["email_verified"]; exists {
		if b, ok := rawVer.(bool); ok {
			emailVerified = b
		}
	}
	groupsClaim := strVal(cfg["oidc_groups_claim"])
	if groupsClaim == "" {
		groupsClaim = "groups"
	}
	userGroups := extractClaimGroups(claims, groupsClaim)

	if len(allowedEmails) > 0 && email != "" && emailVerified {
		for _, e := range allowedEmails {
			if email == e {
				return nil
			}
		}
	}
	if len(allowedDomains) > 0 && email != "" && emailVerified && strings.Contains(email, "@") {
		parts := strings.Split(email, "@")
		dom := parts[len(parts)-1]
		for _, d := range allowedDomains {
			if dom == d {
				return nil
			}
		}
	}
	if len(allowedGroups) > 0 {
		for _, g := range allowedGroups {
			if userGroups[g] {
				return nil
			}
		}
	}
	return errors.New("Authenticated identity does not match Star Panel OIDC access policy (email/domain/group)")
}

// ExchangeOIDCCodeAndVerify completes the Authorization Code + PKCE callback flow.
func ExchangeOIDCCodeAndVerify(db *database.Database, code, state string) (*OIDCIdentity, string, error) {
	now := float64(time.Now().UnixNano()) / 1e9
	var nonce, codeVerifier, redirectURI, redirectAfter string
	err := db.SQL().QueryRow(
		"SELECT nonce, code_verifier, redirect_uri, redirect_after FROM oidc_states WHERE state = ? AND expires_at > ?",
		state, now,
	).Scan(&nonce, &codeVerifier, &redirectURI, &redirectAfter)
	if err != nil {
		return nil, "", errors.New("Invalid or expired OIDC state parameter")
	}
	_, _ = db.SQL().Exec("DELETE FROM oidc_states WHERE state = ?", state)

	cfg := db.GetAllSettings(true)
	if !boolVal(cfg["oidc_enabled"], false) {
		return nil, "", errors.New("OIDC login is disabled")
	}
	issuerURL := strings.TrimSpace(strVal(cfg["oidc_issuer_url"]))
	clientID := strings.TrimSpace(strVal(cfg["oidc_client_id"]))
	clientSecret := strings.TrimSpace(strVal(cfg["oidc_client_secret"]))

	doc, err := DiscoverOIDCProvider(issuerURL)
	if err != nil {
		return nil, "", err
	}

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", clientID)
	form.Set("code_verifier", codeVerifier)
	if clientSecret != "" {
		form.Set("client_secret", clientSecret)
	}

	httpClient := &http.Client{Timeout: 15 * time.Second}
	tokReq, err := http.NewRequest(http.MethodPost, strVal(doc["token_endpoint"]), strings.NewReader(form.Encode()))
	if err != nil {
		return nil, "", err
	}
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokReq.Header.Set("Accept", "application/json")
	tokResp, err := httpClient.Do(tokReq)
	if err != nil {
		return nil, "", fmt.Errorf("Token exchange failed: %w", err)
	}
	defer tokResp.Body.Close()
	if tokResp.StatusCode < 200 || tokResp.StatusCode >= 300 {
		body, _ := io.ReadAll(tokResp.Body)
		return nil, "", fmt.Errorf("Token exchange failed (HTTP %d): %s", tokResp.StatusCode, string(body))
	}

	var tokenData map[string]any
	if err := json.NewDecoder(tokResp.Body).Decode(&tokenData); err != nil {
		return nil, "", fmt.Errorf("Invalid token response: %w", err)
	}
	idToken := strVal(tokenData["id_token"])
	if idToken == "" {
		return nil, "", errors.New("OIDC token endpoint did not return an id_token")
	}

	jwksReq, _ := http.NewRequest(http.MethodGet, strVal(doc["jwks_uri"]), nil)
	jwksReq.Header.Set("Accept", "application/json")
	jwksResp, err := httpClient.Do(jwksReq)
	if err != nil {
		return nil, "", fmt.Errorf("Failed to fetch provider JWKS: %w", err)
	}
	defer jwksResp.Body.Close()
	var jwksData map[string]any
	if err := json.NewDecoder(jwksResp.Body).Decode(&jwksData); err != nil {
		return nil, "", fmt.Errorf("Failed to decode JWKS: %w", err)
	}

	claims, err := verifyOIDCIDToken(idToken, jwksData, strVal(doc["issuer"]), clientID, nonce)
	if err != nil {
		return nil, "", err
	}

	// Optional UserInfo enrichment
	accessToken := strVal(tokenData["access_token"])
	userinfoEndpoint := strVal(doc["userinfo_endpoint"])
	if accessToken != "" && userinfoEndpoint != "" {
		if uiReq, err := http.NewRequest(http.MethodGet, userinfoEndpoint, nil); err == nil {
			uiReq.Header.Set("Authorization", "Bearer "+accessToken)
			uiReq.Header.Set("Accept", "application/json")
			if uiResp, err := httpClient.Do(uiReq); err == nil {
				if uiResp.StatusCode == 200 {
					var uiData map[string]any
					if json.NewDecoder(uiResp.Body).Decode(&uiData) == nil {
						uiSub := strVal(uiData["sub"])
						if uiSub == "" || uiSub == strVal(claims["sub"]) {
							merged := map[string]any{}
							for k, v := range uiData {
								merged[k] = v
							}
							for k, v := range claims {
								merged[k] = v
							}
							claims = merged
						}
					}
				}
				_ = uiResp.Body.Close()
			}
		}
	}

	if err := CheckOIDCAccessPolicy(cfg, claims); err != nil {
		return nil, "", err
	}

	username := strVal(claims["preferred_username"])
	if username == "" {
		username = strVal(claims["email"])
	}
	if username == "" {
		username = strVal(claims["name"])
	}
	if username == "" {
		username = strVal(claims["sub"])
	}
	if username == "" {
		username = "oidc-user"
	}
	displayName := strVal(claims["name"])
	if displayName == "" {
		displayName = username
	}
	if redirectAfter == "" {
		redirectAfter = "/"
	}

	return &OIDCIdentity{
		Username:    username,
		DisplayName: displayName,
		Email:       strVal(claims["email"]),
		AvatarURL:   strVal(claims["picture"]),
		Sub:         strVal(claims["sub"]),
	}, redirectAfter, nil
}

// Shared type conversion helpers for service package.
func strVal(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

func boolVal(v any, fallback bool) bool {
	if v == nil {
		return fallback
	}
	if b, ok := v.(bool); ok {
		return b
	}
	return fallback
}

func intVal(v any, fallback int) int {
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

func stringSliceVal(v any) []string {
	out := make([]string, 0)
	if v == nil {
		return out
	}
	switch s := v.(type) {
	case []string:
		return append(out, s...)
	case []any:
		for _, item := range s {
			if st := strVal(item); st != "" {
				out = append(out, st)
			}
		}
	}
	return out
}

func trimSlice(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func lowerTrimSlice(in []string, trimLeft string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		t := strings.ToLower(strings.TrimSpace(s))
		if trimLeft != "" {
			t = strings.TrimLeft(t, trimLeft)
		}
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}
