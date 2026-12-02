package service

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/staredge-studio/star-panel/internal/config"
	"github.com/staredge-studio/star-panel/internal/database"
	"github.com/staredge-studio/star-panel/internal/sudo"
)

const caddyDisabledMarker = "# [star-panel:disabled]"

// ErrCaddyPermission indicates modifying the Caddyfile requires sudo elevation (HTTP 403).
type ErrCaddyPermission struct {
	Msg string
}

func (e *ErrCaddyPermission) Error() string { return e.Msg }

// ErrCaddyNotFound indicates the requested site or snapshot was not found (HTTP 404).
type ErrCaddyNotFound struct {
	Msg string
}

func (e *ErrCaddyNotFound) Error() string { return e.Msg }

// CaddyPermissionFunc can be overridden in tests to verify sudo enforcement.
var CaddyPermissionFunc = DefaultGetCaddyWritePermission

type caddySettings struct {
	AdminURL      string
	CaddyfilePath string
	Binary        string
	SyncMode      string
}

func getCaddySettings(db *database.Database) caddySettings {
	s := db.GetAllSettings(false)
	rawMain := strings.TrimSpace(strVal(s["caddy_main_config"]))
	var cfPath string
	if rawMain != "" {
		cfPath = config.ExpandPath(rawMain)
	} else if runtime.GOOS != "windows" {
		cfPath = "/etc/caddy/Caddyfile"
	} else {
		cfPath = filepath.Join(db.DataDir, "caddy", "Caddyfile")
	}
	adminURL := strings.TrimRight(strVal(s["caddy_admin_url"]), "/")
	if adminURL == "" {
		adminURL = "http://127.0.0.1:2019"
	}
	bin := strVal(s["caddy_binary"])
	if bin == "" {
		bin = "caddy"
	}
	syncMode := strVal(s["caddy_sync_mode"])
	if syncMode == "" {
		syncMode = "caddyfile"
	}
	return caddySettings{
		AdminURL:      adminURL,
		CaddyfilePath: cfPath,
		Binary:        bin,
		SyncMode:      syncMode,
	}
}

func newCaddyHTTPClient(adminURL string, timeout time.Duration) (*http.Client, string) {
	if strings.HasPrefix(adminURL, "unix://") {
		sockPath := strings.TrimPrefix(adminURL, "unix://")
		tr := &http.Transport{
			Proxy: nil,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sockPath)
			},
		}
		return &http.Client{Transport: tr, Timeout: timeout}, "http://localhost"
	}
	tr := &http.Transport{Proxy: nil} // trust_env=False: never route localhost Admin API through system proxy
	return &http.Client{Transport: tr, Timeout: timeout}, strings.TrimRight(adminURL, "/")
}

// DefaultGetCaddyWritePermission determines whether the current session may modify caddyfilePath.
func DefaultGetCaddyWritePermission(caddyfilePath string, sudoCtx *sudo.Context) map[string]any {
	if runtime.GOOS == "windows" {
		w := isPathDirectWritable(caddyfilePath)
		errMsg := ""
		if !w {
			errMsg = fmt.Sprintf("File %s is not writable", caddyfilePath)
		}
		return map[string]any{"can_write": w, "requires_sudo": false, "sudo_active": false, "write_error": errMsg}
	}
	if sudo.IsRunningAsRoot() {
		return map[string]any{"can_write": true, "requires_sudo": false, "sudo_active": true, "write_error": ""}
	}
	isSystemPath := strings.HasPrefix(caddyfilePath, "/etc/") ||
		strings.HasPrefix(caddyfilePath, "/usr/") ||
		strings.HasPrefix(caddyfilePath, "/var/")
	directWritable := isPathDirectWritable(caddyfilePath)
	needsSudo := isSystemPath || !directWritable
	sudoActive := sudoCtx != nil && sudoCtx.Active

	if needsSudo && !sudoActive {
		return map[string]any{
			"can_write":     false,
			"requires_sudo": true,
			"sudo_active":   false,
			"write_error":   fmt.Sprintf("修改 %s 需要 sudo 提权，当前为只读模式。", caddyfilePath),
		}
	}
	return map[string]any{
		"can_write":     true,
		"requires_sudo": needsSudo,
		"sudo_active":   sudoActive,
		"write_error":   "",
	}
}

func requireCaddyWriteAccess(caddyfilePath string, sudoCtx *sudo.Context) error {
	perm := CaddyPermissionFunc(caddyfilePath, sudoCtx)
	if !boolVal(perm["can_write"], false) {
		msg := strVal(perm["write_error"])
		if msg == "" {
			msg = fmt.Sprintf("Permission denied writing %s", caddyfilePath)
		}
		return &ErrCaddyPermission{Msg: msg}
	}
	return nil
}

func readCaddyfileText(caddyfilePath string, sudoCtx *sudo.Context) (content string, exists bool, readable bool, errMsg string) {
	if _, err := os.Stat(caddyfilePath); err != nil {
		if os.IsNotExist(err) {
			return "", false, true, ""
		}
		if os.IsPermission(err) && sudoCtx != nil && sudoCtx.NeedsSudoPrefix() {
			res := sudo.RunPrivileged([]string{"cat", caddyfilePath}, sudoCtx, "", nil, 10*time.Second)
			if res.ExitCode == 0 {
				return strings.ReplaceAll(res.Stdout, "\r\n", "\n"), true, true, ""
			}
			return "", true, false, strings.TrimSpace(res.Stderr)
		}
		return "", false, false, err.Error()
	}
	raw, err := os.ReadFile(caddyfilePath)
	if err != nil {
		if os.IsPermission(err) {
			if sudoCtx != nil && sudoCtx.NeedsSudoPrefix() {
				res := sudo.RunPrivileged([]string{"cat", caddyfilePath}, sudoCtx, "", nil, 10*time.Second)
				if res.ExitCode == 0 {
					return strings.ReplaceAll(res.Stdout, "\r\n", "\n"), true, true, ""
				}
				return "", true, false, strings.TrimSpace(res.Stderr)
			}
			return "", true, false, fmt.Sprintf("无权限读取 %s，请先开启 sudo 提权。", caddyfilePath)
		}
		return "", true, false, err.Error()
	}
	return strings.ReplaceAll(string(raw), "\r\n", "\n"), true, true, ""
}

func writeCaddyfileText(caddyfilePath, content string, sudoCtx *sudo.Context) error {
	if err := requireCaddyWriteAccess(caddyfilePath, sudoCtx); err != nil {
		return err
	}
	norm := strings.ReplaceAll(content, "\r\n", "\n")
	if norm != "" && !strings.HasSuffix(norm, "\n") {
		norm += "\n"
	}
	return sudo.WritePrivilegedText(caddyfilePath, norm, sudoCtx)
}

// ---------------------------------------------------------------------------
// Caddyfile Lexer & Structural Parser
// ---------------------------------------------------------------------------

func defaultGlobalOptionsMap() map[string]any {
	return map[string]any{
		"email":            "",
		"auto_https":       "",
		"admin":            "",
		"http_port":        "",
		"https_port":       "",
		"default_sni":      "",
		"default_bind":     "",
		"acme_ca":          "",
		"grace_period":     "",
		"local_certs":      false,
		"debug":            false,
		"extra_directives": "",
	}
}

func scanCaddyLine(line string) (string, int, int) {
	n := len(line)
	inQuote := false
	inBacktick := false
	escaped := false
	var code strings.Builder
	opens, closes := 0, 0

	for i := 0; i < n; i++ {
		ch := line[i]
		if inQuote {
			code.WriteByte(ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inQuote = false
			}
			continue
		}
		if inBacktick {
			code.WriteByte(ch)
			if ch == '`' {
				inBacktick = false
			}
			continue
		}
		if ch == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t') {
			break
		}
		if ch == '"' {
			inQuote = true
			code.WriteByte(ch)
			continue
		}
		if ch == '`' {
			inBacktick = true
			code.WriteByte(ch)
			continue
		}
		if ch == '{' || ch == '}' {
			prevWS := i == 0 || line[i-1] == ' ' || line[i-1] == '\t'
			nextWS := i+1 == n || line[i+1] == ' ' || line[i+1] == '\t' || line[i+1] == '#'
			if prevWS && nextWS {
				if ch == '{' {
					opens++
				} else {
					closes++
				}
			}
		}
		code.WriteByte(ch)
	}
	return code.String(), opens, closes
}

func splitCaddyTokens(code string) []string {
	var tokens []string
	var cur strings.Builder
	inQuote := false
	inBacktick := false
	escaped := false
	hasCur := false

	flush := func() {
		if hasCur {
			tokens = append(tokens, cur.String())
			cur.Reset()
			hasCur = false
		}
	}

	for i := 0; i < len(code); i++ {
		ch := code[i]
		if inQuote {
			if escaped {
				cur.WriteByte(ch)
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inQuote = false
			} else {
				cur.WriteByte(ch)
			}
			continue
		}
		if inBacktick {
			if ch == '`' {
				inBacktick = false
			} else {
				cur.WriteByte(ch)
			}
			continue
		}
		if ch == ' ' || ch == '\t' {
			flush()
			continue
		}
		if ch == '"' {
			inQuote = true
			hasCur = true
			continue
		}
		if ch == '`' {
			inBacktick = true
			hasCur = true
			continue
		}
		cur.WriteByte(ch)
		hasCur = true
	}
	flush()
	return tokens
}

var (
	domainSplitRe     = regexp.MustCompile(`[\s,]+`)
	trailingBraceRe   = regexp.MustCompile(`\s+\{\s*$`)
	singleLineBlockRe = regexp.MustCompile(`^(.*?)\s+\{(.*)\}\s*$`)
	siteNameCommentRe = regexp.MustCompile(`^#\s*(?:Managed by Star Panel\s*[—-]\s*|Site:\s*)(.+)$`)
	sanitizeSlugRe    = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)
)

func sanitizeSlug(name string) string {
	s := strings.Trim(sanitizeSlugRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "-"), "-.")
	if s == "" {
		return "site"
	}
	return s
}

func splitDomains(header string) []string {
	cleaned := strings.TrimSpace(header)
	if strings.HasSuffix(cleaned, "{") {
		cleaned = strings.TrimSpace(cleaned[:len(cleaned)-1])
	}
	raw := domainSplitRe.Split(cleaned, -1)
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func uncommentCaddyLine(line string) string {
	s := strings.TrimLeft(line, " \t")
	if strings.HasPrefix(s, "# ") {
		return s[2:]
	}
	if strings.HasPrefix(s, "#") {
		return s[1:]
	}
	return line
}

func commentCaddyBlock(rawBlock string) string {
	lines := strings.Split(strings.Trim(strings.ReplaceAll(rawBlock, "\r\n", "\n"), "\n"), "\n")
	out := make([]string, 0, len(lines)+1)
	out = append(out, caddyDisabledMarker)
	for _, ln := range lines {
		if ln == "" {
			out = append(out, "#")
		} else {
			out = append(out, "# "+ln)
		}
	}
	return strings.Join(out, "\n")
}

func stripSingleIndent(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, ln := range lines {
		switch {
		case strings.HasPrefix(ln, "\t"):
			out = append(out, ln[1:])
		case strings.HasPrefix(ln, "    "):
			out = append(out, ln[4:])
		case strings.HasPrefix(ln, "  "):
			out = append(out, ln[2:])
		default:
			out = append(out, ln)
		}
	}
	return out
}

func parseGlobalOptionsLines(innerLines []string) map[string]any {
	opts := defaultGlobalOptionsMap()
	extra := make([]string, 0)
	for i := 0; i < len(innerLines); {
		rawLine := innerLines[i]
		code, opens, closes := scanCaddyLine(rawLine)
		stripped := strings.TrimSpace(code)
		if stripped == "" {
			if strings.HasPrefix(strings.TrimSpace(rawLine), "#") {
				extra = append(extra, strings.TrimSpace(rawLine))
			}
			i++
			continue
		}
		if opens > closes {
			blockLines := []string{rawLine}
			depth := opens - closes
			i++
			for i < len(innerLines) && depth > 0 {
				bl := innerLines[i]
				_, bo, bc := scanCaddyLine(bl)
				depth += bo - bc
				blockLines = append(blockLines, bl)
				i++
			}
			extra = append(extra, stripSingleIndent(blockLines)...)
			continue
		}
		tokens := splitCaddyTokens(stripped)
		i++
		if len(tokens) == 0 {
			continue
		}
		key, args := tokens[0], tokens[1:]
		switch {
		case key == "email" && len(args) == 1:
			opts["email"] = args[0]
		case key == "auto_https" && len(args) == 1:
			opts["auto_https"] = args[0]
		case key == "admin" && len(args) == 1:
			opts["admin"] = args[0]
		case key == "http_port" && len(args) == 1:
			opts["http_port"] = args[0]
		case key == "https_port" && len(args) == 1:
			opts["https_port"] = args[0]
		case key == "default_sni" && len(args) == 1:
			opts["default_sni"] = args[0]
		case key == "default_bind" && len(args) >= 1:
			opts["default_bind"] = strings.Join(args, " ")
		case key == "acme_ca" && len(args) == 1:
			opts["acme_ca"] = args[0]
		case key == "grace_period" && len(args) == 1:
			opts["grace_period"] = args[0]
		case key == "local_certs" && len(args) == 0:
			opts["local_certs"] = true
		case key == "debug" && len(args) == 0:
			opts["debug"] = true
		default:
			extra = append(extra, stripped)
		}
	}
	opts["extra_directives"] = strings.TrimSpace(strings.Join(extra, "\n"))
	return opts
}

// RenderGlobalOptions renders Caddy's top-level `{ ... }` global options block.
func RenderGlobalOptions(options map[string]any) string {
	var lines []string
	addKV := func(k string) {
		if v := strings.TrimSpace(strVal(options[k])); v != "" {
			lines = append(lines, fmt.Sprintf("\t%s %s", k, v))
		}
	}
	addKV("email")
	addKV("auto_https")
	addKV("admin")
	addKV("http_port")
	addKV("https_port")
	addKV("default_sni")
	addKV("default_bind")
	addKV("acme_ca")
	addKV("grace_period")
	if boolVal(options["local_certs"], false) {
		lines = append(lines, "\tlocal_certs")
	}
	if boolVal(options["debug"], false) {
		lines = append(lines, "\tdebug")
	}
	if extra := strings.TrimSpace(strVal(options["extra_directives"])); extra != "" {
		for _, ln := range strings.Split(extra, "\n") {
			if strings.TrimSpace(ln) != "" {
				lines = append(lines, "\t"+ln)
			} else {
				lines = append(lines, "")
			}
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "{\n" + strings.Join(lines, "\n") + "\n}"
}

func parseSiteDirectives(domains, innerLines []string) (string, map[string]any, bool, string) {
	allHTTPOnly := len(domains) > 0
	for _, d := range domains {
		if !strings.HasPrefix(d, "http://") && d != ":80" {
			allHTTPOnly = false
			break
		}
	}
	tlsMode := "auto"
	if allHTTPOnly {
		tlsMode = "off"
	}
	cfg := map[string]any{
		"tls_mode":              tlsMode,
		"tls_email":             "",
		"tls_cert_path":         "",
		"tls_key_path":          "",
		"upstreams":             []string{},
		"lb_policy":             "",
		"upstream_insecure_tls": false,
		"health_uri":            "",
		"header_up":             []map[string]string{},
		"flush_interval":        "",
		"root_dir":              "",
		"spa_fallback":          false,
		"browse":                false,
		"redirect_target":       "",
		"redirect_code":         308,
		"preserve_uri":          true,
		"compression":           false,
		"security_headers":      false,
		"response_headers":      []map[string]string{},
		"access_log":            false,
		"access_log_path":       "",
		"allow_ips":             []string{},
		"max_body_size":         "",
		"extra_directives":      "",
	}

	hasProxy := false
	proxyCount := 0
	hasStatic := false
	hasRedirect := false
	hasCustom := false
	extraLines := make([]string, 0)
	firstPreview := ""

	for i := 0; i < len(innerLines); {
		rawLine := innerLines[i]
		code, opens, closes := scanCaddyLine(rawLine)
		stripped := strings.TrimSpace(code)
		if stripped == "" {
			i++
			continue
		}
		if firstPreview == "" {
			firstPreview = stripped
		}

		var subLines []string
		rawBlockLines := []string{rawLine}
		if opens > closes {
			depth := opens - closes
			i++
			for i < len(innerLines) && depth > 0 {
				bl := innerLines[i]
				_, bo, bc := scanCaddyLine(bl)
				depth += bo - bc
				rawBlockLines = append(rawBlockLines, bl)
				if depth > 0 {
					subLines = append(subLines, bl)
				}
				i++
			}
		} else {
			i++
		}

		headerCode := trailingBraceRe.ReplaceAllString(stripped, "")
		tokens := splitCaddyTokens(headerCode)
		if len(tokens) == 0 {
			continue
		}
		directive := tokens[0]
		args := tokens[1:]

		switch directive {
		case "tls":
			if len(subLines) > 0 {
				hasCustom = true
				extraLines = append(extraLines, stripSingleIndent(rawBlockLines)...)
			} else if len(args) == 1 && args[0] == "internal" {
				cfg["tls_mode"] = "internal"
			} else if len(args) >= 2 {
				cfg["tls_mode"] = "custom"
				cfg["tls_cert_path"] = args[0]
				cfg["tls_key_path"] = args[1]
			} else if len(args) == 1 && strings.Contains(args[0], "@") {
				cfg["tls_mode"] = "auto"
				cfg["tls_email"] = args[0]
			} else {
				hasCustom = true
				extraLines = append(extraLines, stripped)
			}

		case "encode":
			cfg["compression"] = true

		case "request_body":
			if len(subLines) == 0 && len(args) == 1 {
				cfg["max_body_size"] = args[0]
			} else if len(subLines) > 0 {
				matched := false
				for _, sl := range subLines {
					sc, _, _ := scanCaddyLine(sl)
					st := splitCaddyTokens(strings.TrimSpace(sc))
					if len(st) >= 2 && st[0] == "max_size" {
						cfg["max_body_size"] = st[1]
						matched = true
					}
				}
				if !matched {
					hasCustom = true
					extraLines = append(extraLines, stripSingleIndent(rawBlockLines)...)
				}
			} else {
				hasCustom = true
				extraLines = append(extraLines, stripped)
			}

		case "@denied":
			if len(args) >= 3 && args[0] == "not" && args[1] == "remote_ip" {
				cfg["allow_ips"] = append([]string{}, args[2:]...)
			} else {
				hasCustom = true
				extraLines = append(extraLines, stripSingleIndent(rawBlockLines)...)
			}

		case "respond":
			if len(args) > 0 && args[0] == "@denied" {
				// paired with allow_ips
			} else {
				hasCustom = true
				extraLines = append(extraLines, stripSingleIndent(rawBlockLines)...)
			}

		case "reverse_proxy":
			hasMatcher := len(args) > 0 && (strings.HasPrefix(args[0], "/") || strings.HasPrefix(args[0], "@") || args[0] == "*")
			if hasMatcher || proxyCount > 0 {
				hasCustom = true
				extraLines = append(extraLines, stripSingleIndent(rawBlockLines)...)
			} else {
				hasProxy = true
				proxyCount++
				ups := make([]string, 0, len(args))
				for _, a := range args {
					if a != "{" && a != "}" {
						ups = append(ups, a)
					}
				}
				cfg["upstreams"] = ups
				headerUp := make([]map[string]string, 0)
				for j := 0; j < len(subLines); {
					sc, so, scl := scanCaddyLine(subLines[j])
					st := splitCaddyTokens(trailingBraceRe.ReplaceAllString(strings.TrimSpace(sc), ""))
					if len(st) == 0 {
						j++
						continue
					}
					switch {
					case st[0] == "lb_policy" && len(st) >= 2:
						cfg["lb_policy"] = st[1]
					case st[0] == "health_uri" && len(st) >= 2:
						cfg["health_uri"] = st[1]
					case st[0] == "flush_interval" && len(st) >= 2:
						cfg["flush_interval"] = st[1]
					case st[0] == "header_up" && len(st) >= 3:
						headerUp = append(headerUp, map[string]string{"key": st[1], "value": st[2]})
					case st[0] == "transport" && so > scl:
						d := so - scl
						j++
						for j < len(subLines) && d > 0 {
							tsc, tso, tscl := scanCaddyLine(subLines[j])
							d += tso - tscl
							if strings.Contains(tsc, "tls_insecure_skip_verify") {
								cfg["upstream_insecure_tls"] = true
							}
							j++
						}
						continue
					default:
						hasCustom = true
					}
					j++
				}
				cfg["header_up"] = headerUp
			}

		case "root":
			if len(args) >= 2 && args[0] == "*" {
				cfg["root_dir"] = args[1]
			} else if len(args) == 1 {
				cfg["root_dir"] = args[0]
			} else {
				hasCustom = true
				extraLines = append(extraLines, stripSingleIndent(rawBlockLines)...)
			}

		case "try_files":
			hasPath, hasIndex := false, false
			for _, a := range args {
				if a == "{path}" {
					hasPath = true
				}
				if a == "/index.html" {
					hasIndex = true
				}
			}
			if hasPath && hasIndex {
				cfg["spa_fallback"] = true
			} else {
				hasCustom = true
				extraLines = append(extraLines, stripped)
			}

		case "file_server":
			hasStatic = true
			for _, a := range args {
				if a == "browse" {
					cfg["browse"] = true
				}
			}
			if len(subLines) > 0 {
				hasCustom = true
				extraLines = append(extraLines, stripSingleIndent(rawBlockLines)...)
			}

		case "redir":
			if len(args) >= 1 && !strings.HasPrefix(args[0], "/") && !strings.HasPrefix(args[0], "@") {
				hasRedirect = true
				target := args[0]
				if strings.HasSuffix(target, "{uri}") {
					cfg["preserve_uri"] = true
					cfg["redirect_target"] = strings.TrimSuffix(target, "{uri}")
				} else {
					cfg["preserve_uri"] = false
					cfg["redirect_target"] = target
				}
				if len(args) >= 2 {
					if codeNum, err := strconv.Atoi(args[1]); err == nil {
						cfg["redirect_code"] = codeNum
					}
				}
			} else {
				hasCustom = true
				extraLines = append(extraLines, stripped)
			}

		case "header":
			if len(subLines) > 0 {
				joined := strings.Join(subLines, "\n")
				if strings.Contains(joined, "Strict-Transport-Security") && strings.Contains(joined, "X-Content-Type-Options") {
					cfg["security_headers"] = true
				} else {
					hasCustom = true
					extraLines = append(extraLines, stripSingleIndent(rawBlockLines)...)
				}
			} else {
				hasCustom = true
				extraLines = append(extraLines, stripped)
			}

		case "log":
			if len(subLines) > 0 {
				matchedFile := false
				for _, sl := range subLines {
					sc, _, _ := scanCaddyLine(sl)
					st := splitCaddyTokens(trailingBraceRe.ReplaceAllString(strings.TrimSpace(sc), ""))
					if len(st) >= 3 && st[0] == "output" && st[1] == "file" {
						cfg["access_log"] = true
						cfg["access_log_path"] = st[2]
						matchedFile = true
						break
					}
				}
				if !matchedFile {
					hasCustom = true
					extraLines = append(extraLines, stripSingleIndent(rawBlockLines)...)
				}
			} else {
				hasCustom = true
				extraLines = append(extraLines, stripped)
			}

		default:
			hasCustom = true
			extraLines = append(extraLines, stripSingleIndent(rawBlockLines)...)
		}
	}

	cfg["extra_directives"] = strings.TrimSpace(strings.Join(extraLines, "\n"))

	var siteType, summary string
	switch {
	case hasProxy && !hasStatic && !hasRedirect:
		siteType = "proxy"
		ups := cfg["upstreams"].([]string)
		summary = "reverse_proxy → " + strings.Join(ups, ", ")
	case hasStatic && !hasProxy && !hasRedirect:
		siteType = "static"
		root := strVal(cfg["root_dir"])
		if root == "" {
			root = "."
		}
		spa := ""
		if boolVal(cfg["spa_fallback"], false) {
			spa = " (SPA)"
		}
		summary = "file_server → " + root + spa
	case hasRedirect && !hasProxy && !hasStatic:
		siteType = "redirect"
		summary = fmt.Sprintf("redir %d → %s", intVal(cfg["redirect_code"], 308), strVal(cfg["redirect_target"]))
	default:
		siteType = "raw"
		if firstPreview != "" {
			summary = firstPreview
		} else {
			summary = "Custom Caddyfile"
		}
	}
	return siteType, cfg, hasCustom, summary
}

func extractPrecedingSiteName(lines []string, startLine int) string {
	if startLine <= 0 {
		return ""
	}
	prev := strings.TrimSpace(lines[startLine-1])
	if m := siteNameCommentRe.FindStringSubmatch(prev); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func shortSHA1(s string) string {
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:])[:8]
}

// ParseCaddyfile parses a full Caddyfile into global options, sites, snippets, and imports with exact line spans.
func ParseCaddyfile(text string) map[string]any {
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	var lines []string
	if norm != "" {
		lines = strings.Split(norm, "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
	}
	n := len(lines)

	globalBlock := map[string]any{
		"exists":     false,
		"start_line": -1,
		"end_line":   -1,
		"raw_block":  "",
		"options":    defaultGlobalOptionsMap(),
	}
	sites := make([]map[string]any, 0)
	snippets := make([]map[string]any, 0)
	imports := make([]map[string]any, 0)
	seenNonGlobal := false

	for i := 0; i < n; {
		rawLine := lines[i]
		strippedRaw := strings.TrimSpace(rawLine)
		if strippedRaw == "" {
			i++
			continue
		}

		// Disabled site managed by Star Panel
		if strippedRaw == caddyDisabledMarker {
			start := i
			j := i + 1
			var uncommented []string
			for j < n && strings.HasPrefix(strings.TrimLeft(lines[j], " \t"), "#") {
				uncommented = append(uncommented, uncommentCaddyLine(lines[j]))
				j++
			}
			end := j - 1
			if len(uncommented) > 0 {
				blockText := strings.Join(uncommented, "\n")
				subParsed := ParseCaddyfile(blockText)
				subSites := subParsed["sites"].([]map[string]any)
				if len(subSites) > 0 {
					subSite := subSites[0]
					idx := len(sites)
					doms := stringSliceVal(subSite["domains"])
					key := fmt.Sprintf("disabled:%d:%s", idx, strings.Join(doms, ","))
					subSite["id"] = fmt.Sprintf("s-%d-%s", idx, shortSHA1(key))
					subSite["index"] = idx
					subSite["enabled"] = false
					subSite["start_line"] = start
					subSite["end_line"] = end
					subSite["caddyfile_content"] = blockText
					if c, ok := subSite["config"].(map[string]any); ok {
						c["raw_caddyfile"] = blockText
					}
					sites = append(sites, subSite)
					seenNonGlobal = true
				}
			}
			i = j
			continue
		}

		code, opens, closes := scanCaddyLine(rawLine)
		stripped := strings.TrimSpace(code)
		if stripped == "" {
			i++
			continue
		}

		// Global options block `{ ... }` at top of Caddyfile
		if !seenNonGlobal && !boolVal(globalBlock["exists"], false) && stripped == "{" && opens == 1 && closes == 0 {
			start := i
			depth := 1
			var inner []string
			i++
			for i < n && depth > 0 {
				_, bo, bc := scanCaddyLine(lines[i])
				depth += bo - bc
				if depth > 0 {
					inner = append(inner, lines[i])
				}
				i++
			}
			end := i - 1
			globalBlock = map[string]any{
				"exists":     true,
				"start_line": start,
				"end_line":   end,
				"raw_block":  strings.Join(lines[start:end+1], "\n"),
				"options":    parseGlobalOptionsLines(inner),
			}
			continue
		}

		seenNonGlobal = true

		// Top-level import directive
		if opens == 0 && closes == 0 && (strings.HasPrefix(stripped, "import ") || strings.HasPrefix(stripped, "import\t")) {
			imports = append(imports, map[string]any{"line": i, "directive": stripped})
			i++
			continue
		}

		// Multi-line comma-continued site addresses
		start := i
		headerLines := []string{stripped}
		if opens == 0 && closes == 0 && strings.HasSuffix(stripped, ",") {
			i++
			for i < n {
				c2, o2, cl2 := scanCaddyLine(lines[i])
				s2 := strings.TrimSpace(c2)
				if s2 != "" {
					headerLines = append(headerLines, s2)
				}
				opens += o2
				closes += cl2
				if opens > 0 {
					break
				}
				if s2 != "" && !strings.HasSuffix(s2, ",") {
					break
				}
				i++
			}
		}
		combinedHeader := strings.Join(headerLines, " ")

		// Standard `{ ... }` block
		if opens > 0 {
			depth := opens - closes
			var innerLines []string
			var headerOnly string
			var end int
			if depth == 0 {
				if m := singleLineBlockRe.FindStringSubmatch(combinedHeader); len(m) == 3 {
					headerOnly = strings.TrimSpace(m[1])
					if bodyInline := strings.TrimSpace(m[2]); bodyInline != "" {
						innerLines = append(innerLines, "\t"+bodyInline)
					}
				} else {
					headerOnly = combinedHeader
				}
				end = i
				i++
			} else {
				headerOnly = strings.TrimSpace(trailingBraceRe.ReplaceAllString(combinedHeader, ""))
				i++
				for i < n && depth > 0 {
					_, bo, bc := scanCaddyLine(lines[i])
					depth += bo - bc
					if depth > 0 {
						innerLines = append(innerLines, lines[i])
					}
					i++
				}
				end = i - 1
			}

			rawBlock := strings.Join(lines[start:end+1], "\n")
			if strings.HasPrefix(headerOnly, "(") && strings.HasSuffix(headerOnly, ")") {
				snippets = append(snippets, map[string]any{
					"name":       strings.TrimSpace(headerOnly[1 : len(headerOnly)-1]),
					"start_line": start,
					"end_line":   end,
					"raw_block":  rawBlock,
				})
				continue
			}

			domains := splitDomains(headerOnly)
			siteType, cfg, hasCustom, summary := parseSiteDirectives(domains, innerLines)
			cfg["raw_caddyfile"] = rawBlock
			idx := len(sites)
			name := extractPrecedingSiteName(lines, start)
			if name == "" {
				if len(domains) > 0 {
					name = domains[0]
				} else {
					name = fmt.Sprintf("site-%d", idx+1)
				}
			}
			key := fmt.Sprintf("active:%d:%s", idx, strings.Join(domains, ","))
			sites = append(sites, map[string]any{
				"id":                    fmt.Sprintf("s-%d-%s", idx, shortSHA1(key)),
				"index":                 idx,
				"name":                  name,
				"domains":               domains,
				"site_type":             siteType,
				"enabled":               true,
				"config":                cfg,
				"caddyfile_content":     rawBlock,
				"summary":               summary,
				"has_custom_directives": hasCustom,
				"syntax_warning":        "",
				"start_line":            start,
				"end_line":              end,
			})
			continue
		}

		// Recovery for brace-less / missing-'{' site block (e.g. `fs.o3.hk:2\n\ttls ...\n}`)
		if opens == 0 && closes == 0 {
			j := i + 1
			var innerLines []string
			foundClose := false
			sawIndented := false
			for j < n {
				lnJ := lines[j]
				cj, oj, clj := scanCaddyLine(lnJ)
				sj := strings.TrimSpace(cj)
				if sj == "" {
					innerLines = append(innerLines, lnJ)
					j++
					continue
				}
				if sj == "}" && clj == 1 && oj == 0 {
					foundClose = true
					j++
					break
				}
				if strings.HasPrefix(lnJ, " ") || strings.HasPrefix(lnJ, "\t") {
					sawIndented = true
					innerLines = append(innerLines, lnJ)
					j++
					continue
				}
				break
			}
			if foundClose || sawIndented {
				end := j - 1
				for !foundClose && end > start && strings.TrimSpace(lines[end]) == "" {
					end--
					if len(innerLines) > 0 {
						innerLines = innerLines[:len(innerLines)-1]
					}
				}
				rawBlock := strings.Join(lines[start:end+1], "\n")
				domains := splitDomains(combinedHeader)
				siteType, cfg, hasCustom, summary := parseSiteDirectives(domains, innerLines)
				cfg["raw_caddyfile"] = rawBlock
				idx := len(sites)
				name := extractPrecedingSiteName(lines, start)
				if name == "" {
					if len(domains) > 0 {
						name = domains[0]
					} else {
						name = fmt.Sprintf("site-%d", idx+1)
					}
				}
				warn := ""
				if foundClose {
					warn = "该站点块缺少开括号 '{'"
				}
				key := fmt.Sprintf("recover:%d:%s", idx, strings.Join(domains, ","))
				sites = append(sites, map[string]any{
					"id":                    fmt.Sprintf("s-%d-%s", idx, shortSHA1(key)),
					"index":                 idx,
					"name":                  name,
					"domains":               domains,
					"site_type":             siteType,
					"enabled":               true,
					"config":                cfg,
					"caddyfile_content":     rawBlock,
					"summary":               summary,
					"has_custom_directives": hasCustom,
					"syntax_warning":        warn,
					"start_line":            start,
					"end_line":              end,
				})
				i = end + 1
				continue
			}
		}

		i++
	}

	return map[string]any{
		"global_options": globalBlock,
		"sites":          sites,
		"snippets":       snippets,
		"imports":        imports,
	}
}

// GenerateSiteCaddyfile renders a clean Caddyfile v2 block from structured form payload.
func GenerateSiteCaddyfile(site map[string]any) string {
	siteType := strVal(site["site_type"])
	if siteType == "" {
		siteType = "proxy"
	}
	cfg, _ := site["config"].(map[string]any)
	if cfg == nil {
		cfg = map[string]any{}
	}
	domains := trimSlice(stringSliceVal(site["domains"]))

	if siteType == "raw" {
		if rawText := strings.TrimSpace(strVal(cfg["raw_caddyfile"])); rawText != "" {
			return rawText + "\n"
		}
		hdr := ":8080"
		if len(domains) > 0 {
			hdr = strings.Join(domains, ", ")
		}
		return fmt.Sprintf("%s {\n\trespond \"OK\"\n}\n", hdr)
	}

	tlsMode := strVal(cfg["tls_mode"])
	if tlsMode == "" {
		tlsMode = "auto"
	}
	formattedDomains := make([]string, 0, len(domains))
	for _, d := range domains {
		if tlsMode == "off" && !strings.HasPrefix(d, "http://") && !strings.HasPrefix(d, "https://") && !strings.HasPrefix(d, ":") {
			formattedDomains = append(formattedDomains, "http://"+d)
		} else {
			formattedDomains = append(formattedDomains, d)
		}
	}
	header := ":8080"
	if len(formattedDomains) > 0 {
		header = strings.Join(formattedDomains, ", ")
	}

	lines := []string{header + " {"}

	switch tlsMode {
	case "internal":
		lines = append(lines, "\ttls internal")
	case "custom":
		cert := strings.TrimSpace(strVal(cfg["tls_cert_path"]))
		key := strings.TrimSpace(strVal(cfg["tls_key_path"]))
		if cert != "" && key != "" {
			lines = append(lines, fmt.Sprintf("\ttls %s %s", cert, key))
		}
	case "auto":
		if email := strings.TrimSpace(strVal(cfg["tls_email"])); email != "" {
			lines = append(lines, "\ttls "+email)
		}
	}

	if boolVal(cfg["compression"], false) {
		lines = append(lines, "\tencode zstd gzip")
	}

	if maxBody := strings.TrimSpace(strVal(cfg["max_body_size"])); maxBody != "" {
		lines = append(lines, "\trequest_body {", "\t\tmax_size "+maxBody, "\t}")
	}

	if allowIPs := trimSlice(stringSliceVal(cfg["allow_ips"])); len(allowIPs) > 0 {
		lines = append(lines, "\t@denied not remote_ip "+strings.Join(allowIPs, " "))
		lines = append(lines, "\trespond @denied \"Access Denied\" 403")
	}

	var customHeaders []map[string]string
	if rawH, ok := cfg["response_headers"].([]any); ok {
		for _, item := range rawH {
			if hm, ok := item.(map[string]any); ok {
				customHeaders = append(customHeaders, map[string]string{"key": strVal(hm["key"]), "value": strVal(hm["value"])})
			}
		}
	}
	if boolVal(cfg["security_headers"], false) {
		lines = append(lines,
			"\theader {",
			"\t\tStrict-Transport-Security \"max-age=31536000; includeSubDomains; preload\"",
			"\t\tX-Content-Type-Options \"nosniff\"",
			"\t\tX-Frame-Options \"SAMEORIGIN\"",
			"\t\tReferrer-Policy \"strict-origin-when-cross-origin\"",
			"\t\t-Server",
		)
		for _, h := range customHeaders {
			k, v := strings.TrimSpace(h["key"]), strings.TrimSpace(h["value"])
			if k != "" {
				if v != "" {
					lines = append(lines, fmt.Sprintf("\t\t%s \"%s\"", k, v))
				} else {
					lines = append(lines, "\t\t-"+k)
				}
			}
		}
		lines = append(lines, "\t}")
	} else if len(customHeaders) > 0 {
		lines = append(lines, "\theader {")
		for _, h := range customHeaders {
			k, v := strings.TrimSpace(h["key"]), strings.TrimSpace(h["value"])
			if k != "" {
				if v != "" {
					lines = append(lines, fmt.Sprintf("\t\t%s \"%s\"", k, v))
				} else {
					lines = append(lines, "\t\t-"+k)
				}
			}
		}
		lines = append(lines, "\t}")
	}

	switch siteType {
	case "proxy":
		upstreams := trimSlice(stringSliceVal(cfg["upstreams"]))
		if len(upstreams) == 0 {
			upstreams = []string{"127.0.0.1:8080"}
		}
		lbPolicy := strings.TrimSpace(strVal(cfg["lb_policy"]))
		insecureTLS := boolVal(cfg["upstream_insecure_tls"], false)
		healthURI := strings.TrimSpace(strVal(cfg["health_uri"]))
		flushInterval := strings.TrimSpace(strVal(cfg["flush_interval"]))
		var headerUp []map[string]string
		if rawHU, ok := cfg["header_up"].([]any); ok {
			for _, item := range rawHU {
				if hm, ok := item.(map[string]any); ok {
					headerUp = append(headerUp, map[string]string{"key": strVal(hm["key"]), "value": strVal(hm["value"])})
				}
			}
		}
		hasBlock := lbPolicy != "" || insecureTLS || healthURI != "" || flushInterval != "" || len(headerUp) > 0
		upStr := strings.Join(upstreams, " ")
		if !hasBlock {
			lines = append(lines, "\treverse_proxy "+upStr)
		} else {
			lines = append(lines, "\treverse_proxy "+upStr+" {")
			if lbPolicy != "" {
				lines = append(lines, "\t\tlb_policy "+lbPolicy)
			}
			if healthURI != "" {
				lines = append(lines, "\t\thealth_uri "+healthURI)
			}
			if flushInterval != "" {
				lines = append(lines, "\t\tflush_interval "+flushInterval)
			}
			for _, hu := range headerUp {
				if k := strings.TrimSpace(hu["key"]); k != "" {
					lines = append(lines, fmt.Sprintf("\t\theader_up %s \"%s\"", k, strings.TrimSpace(hu["value"])))
				}
			}
			if insecureTLS {
				lines = append(lines, "\t\ttransport http {", "\t\t\ttls_insecure_skip_verify", "\t\t}")
			}
			lines = append(lines, "\t}")
		}
	case "static":
		rootDir := strings.TrimSpace(strVal(cfg["root_dir"]))
		if rootDir == "" {
			rootDir = "/var/www/html"
		}
		lines = append(lines, "\troot * "+rootDir)
		if boolVal(cfg["spa_fallback"], false) {
			lines = append(lines, "\ttry_files {path} /index.html")
		}
		if boolVal(cfg["browse"], false) {
			lines = append(lines, "\tfile_server browse")
		} else {
			lines = append(lines, "\tfile_server")
		}
	case "redirect":
		target := strings.TrimRight(strings.TrimSpace(strVal(cfg["redirect_target"])), "/")
		if target == "" {
			target = "https://example.com"
		}
		code := intVal(cfg["redirect_code"], 308)
		suffix := ""
		if boolVal(cfg["preserve_uri"], true) {
			suffix = "{uri}"
		}
		lines = append(lines, fmt.Sprintf("\tredir %s%s %d", target, suffix, code))
	}

	if boolVal(cfg["access_log"], false) {
		logPath := strings.TrimSpace(strVal(cfg["access_log_path"]))
		if logPath == "" {
			logPath = fmt.Sprintf("/var/log/caddy/%s.log", sanitizeSlug(strVal(site["name"])))
		}
		lines = append(lines,
			"\tlog {",
			fmt.Sprintf("\t\toutput file %s {", logPath),
			"\t\t\troll_size 50mb",
			"\t\t\troll_keep 5",
			"\t\t}",
			"\t}",
		)
	}

	if extra := strings.TrimSpace(strVal(cfg["extra_directives"])); extra != "" {
		for _, ln := range strings.Split(extra, "\n") {
			if strings.TrimSpace(ln) != "" {
				lines = append(lines, "\t"+ln)
			} else {
				lines = append(lines, "")
			}
		}
	}

	lines = append(lines, "}")
	return strings.Join(lines, "\n") + "\n"
}

// ---------------------------------------------------------------------------
// Surgical Line-Span Rewriting
// ---------------------------------------------------------------------------

func replaceLineSpan(original string, startLine, endLine int, replacement *string) string {
	lines := strings.Split(strings.ReplaceAll(original, "\r\n", "\n"), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	var newLines []string
	if replacement == nil || strings.TrimSpace(*replacement) == "" {
		delStart, delEnd := startLine, endLine
		if delEnd+1 < len(lines) && strings.TrimSpace(lines[delEnd+1]) == "" {
			delEnd++
		} else if delStart > 0 && strings.TrimSpace(lines[delStart-1]) == "" {
			delStart--
		}
		newLines = append(newLines, lines[:delStart]...)
		if delEnd+1 < len(lines) {
			newLines = append(newLines, lines[delEnd+1:]...)
		}
	} else {
		repLines := strings.Split(strings.Trim(strings.ReplaceAll(*replacement, "\r\n", "\n"), "\n"), "\n")
		newLines = append(newLines, lines[:startLine]...)
		newLines = append(newLines, repLines...)
		if endLine+1 < len(lines) {
			newLines = append(newLines, lines[endLine+1:]...)
		}
	}
	out := strings.Trim(strings.Join(newLines, "\n"), "\n")
	if out == "" {
		return ""
	}
	return out + "\n"
}

func appendSiteBlock(original, block string) string {
	cleanBlock := strings.Trim(strings.ReplaceAll(block, "\r\n", "\n"), "\n")
	if strings.TrimSpace(original) == "" {
		return cleanBlock + "\n"
	}
	lines := strings.Split(strings.ReplaceAll(original, "\r\n", "\n"), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	insertAt := len(lines)
	idx := len(lines) - 1
	for idx >= 0 && strings.TrimSpace(lines[idx]) == "" {
		idx--
	}
	if idx >= 0 {
		s := strings.TrimSpace(lines[idx])
		if strings.HasPrefix(s, "import ") || strings.HasPrefix(s, "import\t") {
			topImport := idx
			for topImport > 0 {
				prev := strings.TrimSpace(lines[topImport-1])
				if strings.HasPrefix(prev, "import ") || strings.HasPrefix(prev, "import\t") || strings.HasPrefix(prev, "#") {
					topImport--
				} else {
					break
				}
			}
			insertAt = topImport
		}
	}

	before := strings.TrimRight(strings.Join(lines[:insertAt], "\n"), "\n")
	after := strings.TrimLeft(strings.Join(lines[insertAt:], "\n"), "\n")
	var parts []string
	if before != "" {
		parts = append(parts, before)
	}
	if cleanBlock != "" {
		parts = append(parts, cleanBlock)
	}
	if after != "" {
		parts = append(parts, after)
	}
	return strings.Join(parts, "\n\n") + "\n"
}

func upsertGlobalBlock(original string, parsed map[string]any, newGlobal string) string {
	g := parsed["global_options"].(map[string]any)
	clean := strings.Trim(strings.ReplaceAll(newGlobal, "\r\n", "\n"), "\n")
	if boolVal(g["exists"], false) {
		var rep *string
		if clean != "" {
			rep = &clean
		}
		return replaceLineSpan(original, intVal(g["start_line"], 0), intVal(g["end_line"], 0), rep)
	}
	if clean == "" {
		return original
	}
	rest := strings.TrimLeft(strings.ReplaceAll(original, "\r\n", "\n"), "\n")
	if rest == "" {
		return clean + "\n"
	}
	return clean + "\n\n" + rest
}

// ---------------------------------------------------------------------------
// Public Caddy Service API
// ---------------------------------------------------------------------------

func CreateCaddySnapshot(db *database.Database, actor, caddyfileText, comment string) int64 {
	res, err := db.SQL().Exec(
		"INSERT INTO caddy_snapshots (created_at, actor, comment, caddyfile_bundle, sites_json) VALUES (?, ?, ?, ?, '[]')",
		float64(time.Now().UnixNano())/1e9, actor, comment, caddyfileText,
	)
	if err != nil {
		return 0
	}
	id, _ := res.LastInsertId()
	return id
}

func ListCaddySnapshots(db *database.Database, limit int) []map[string]any {
	if limit <= 0 {
		limit = 30
	}
	out := make([]map[string]any, 0)
	rows, err := db.SQL().Query(
		"SELECT id, created_at, actor, comment, caddyfile_bundle FROM caddy_snapshots ORDER BY id DESC LIMIT ?",
		limit,
	)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var createdAt float64
		var actor, comment, bundle string
		if err := rows.Scan(&id, &createdAt, &actor, &comment, &bundle); err == nil {
			out = append(out, map[string]any{
				"id":               id,
				"created_at":       createdAt,
				"actor":            actor,
				"comment":          comment,
				"caddyfile_bundle": bundle,
			})
		}
	}
	return out
}

func GetCaddyStatus(db *database.Database, sudoCtx *sudo.Context) map[string]any {
	cfg := getCaddySettings(db)
	perm := CaddyPermissionFunc(cfg.CaddyfilePath, sudoCtx)
	content, exists, readable, readErr := readCaddyfileText(cfg.CaddyfilePath, sudoCtx)

	var parsed map[string]any
	if readable {
		parsed = ParseCaddyfile(content)
	} else {
		parsed = map[string]any{
			"sites":    []map[string]any{},
			"snippets": []map[string]any{},
			"imports":  []map[string]any{},
		}
	}

	binPath, _ := exec.LookPath(cfg.Binary)
	cliVersion := ""
	if binPath != "" {
		res := sudo.RunPrivileged([]string{binPath, "version"}, nil, "", nil, 3*time.Second)
		if res.ExitCode == 0 {
			if lines := strings.Split(strings.TrimSpace(res.Stdout), "\n"); len(lines) > 0 {
				cliVersion = strings.TrimSpace(lines[0])
			}
		}
	}

	adminReachable := false
	adminError := ""
	upstreams := make([]any, 0)
	liveApps := make([]string, 0)

	client, base := newCaddyHTTPClient(cfg.AdminURL, 2500*time.Millisecond)
	if resp, err := client.Get(base + "/config/"); err == nil {
		if resp.StatusCode == 200 {
			adminReachable = true
			var data map[string]any
			if json.NewDecoder(resp.Body).Decode(&data) == nil {
				if apps, ok := data["apps"].(map[string]any); ok {
					for k := range apps {
						liveApps = append(liveApps, k)
					}
				}
			}
		} else {
			adminError = fmt.Sprintf("Admin API returned HTTP %d", resp.StatusCode)
		}
		_ = resp.Body.Close()

		if adminReachable {
			if ru, err := client.Get(base + "/reverse_proxy/upstreams"); err == nil {
				if ru.StatusCode == 200 {
					var ups []any
					if json.NewDecoder(ru.Body).Decode(&ups) == nil {
						upstreams = ups
					}
				}
				_ = ru.Body.Close()
			}
		}
	} else {
		adminError = err.Error()
	}

	var mtime float64
	if exists {
		if fi, err := os.Stat(cfg.CaddyfilePath); err == nil {
			mtime = float64(fi.ModTime().UnixNano()) / 1e9
		}
	}

	rawImports := parsed["imports"].([]map[string]any)
	importDirectives := make([]string, 0, len(rawImports))
	for _, imp := range rawImports {
		importDirectives = append(importDirectives, strVal(imp["directive"]))
	}

	if adminReachable {
		adminError = ""
	}
	return map[string]any{
		"caddyfile_path":   cfg.CaddyfilePath,
		"caddyfile_exists": exists,
		"caddyfile_mtime":  mtime,
		"readable":         readable,
		"read_error":       readErr,
		"can_write":        perm["can_write"],
		"requires_sudo":    perm["requires_sudo"],
		"sudo_active":      perm["sudo_active"],
		"write_error":      perm["write_error"],
		"admin_url":        cfg.AdminURL,
		"admin_reachable":  adminReachable,
		"admin_error":      adminError,
		"binary_installed": binPath != "",
		"binary_path":      binPath,
		"cli_version":      cliVersion,
		"live_apps":        liveApps,
		"upstreams":        upstreams,
		"site_count":       len(parsed["sites"].([]map[string]any)),
		"snippets_count":   len(parsed["snippets"].([]map[string]any)),
		"imports":          importDirectives,
	}
}

func LoadCaddyfileState(db *database.Database, sudoCtx *sudo.Context) map[string]any {
	cfg := getCaddySettings(db)
	perm := CaddyPermissionFunc(cfg.CaddyfilePath, sudoCtx)
	content, exists, readable, readErr := readCaddyfileText(cfg.CaddyfilePath, sudoCtx)

	var parsed map[string]any
	if readable {
		parsed = ParseCaddyfile(content)
	} else {
		parsed = map[string]any{
			"global_options": map[string]any{
				"exists":     false,
				"start_line": -1,
				"end_line":   -1,
				"raw_block":  "",
				"options":    defaultGlobalOptionsMap(),
			},
			"sites":    []map[string]any{},
			"snippets": []map[string]any{},
			"imports":  []map[string]any{},
		}
	}

	var mtime float64
	if exists {
		if fi, err := os.Stat(cfg.CaddyfilePath); err == nil {
			mtime = float64(fi.ModTime().UnixNano()) / 1e9
		}
	}
	sites := parsed["sites"].([]map[string]any)
	for _, s := range sites {
		s["updated_at"] = mtime
	}

	return map[string]any{
		"caddyfile_path":     cfg.CaddyfilePath,
		"caddyfile_exists":   exists,
		"readable":           readable,
		"read_error":         readErr,
		"can_write":          perm["can_write"],
		"requires_sudo":      perm["requires_sudo"],
		"sudo_active":        perm["sudo_active"],
		"write_error":        perm["write_error"],
		"sites":              sites,
		"global_options":     parsed["global_options"],
		"snippets":           parsed["snippets"],
		"imports":            parsed["imports"],
		"full_caddyfile":     content,
		"combined_caddyfile": content,
	}
}

func ValidateCaddyfile(db *database.Database, caddyfileText string) map[string]any {
	cfg := getCaddySettings(db)
	if binPath, err := exec.LookPath(cfg.Binary); err == nil && binPath != "" {
		res := sudo.RunPrivileged([]string{binPath, "adapt", "--config", "-", "--adapter", "caddyfile"}, nil, caddyfileText, nil, 10*time.Second)
		if res.ExitCode == 0 {
			var adapted map[string]any
			_ = json.Unmarshal([]byte(res.Stdout), &adapted)
			return map[string]any{"valid": true, "method": "cli", "adapted_json": adapted}
		}
		errTxt := strings.TrimSpace(res.Stderr)
		if errTxt == "" {
			errTxt = strings.TrimSpace(res.Stdout)
		}
		return map[string]any{"valid": false, "method": "cli", "error": errTxt}
	}

	client, base := newCaddyHTTPClient(cfg.AdminURL, 4*time.Second)
	req, err := http.NewRequest(http.MethodPost, base+"/adapt", strings.NewReader(caddyfileText))
	if err == nil {
		req.Header.Set("Content-Type", "text/caddyfile")
		if resp, err := client.Do(req); err == nil {
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == 200 {
				var adapted map[string]any
				_ = json.Unmarshal(body, &adapted)
				return map[string]any{"valid": true, "method": "admin_api", "adapted_json": adapted}
			}
			return map[string]any{"valid": false, "method": "admin_api", "error": string(body)}
		}
	}

	// Lightweight brace-balance check
	depth := 0
	for _, ln := range strings.Split(strings.ReplaceAll(caddyfileText, "\r\n", "\n"), "\n") {
		_, o, c := scanCaddyLine(ln)
		depth += o - c
		if depth < 0 {
			return map[string]any{"valid": false, "method": "syntax_basic", "error": "Unexpected closing brace '}'"}
		}
	}
	if depth != 0 {
		return map[string]any{"valid": false, "method": "syntax_basic", "error": "Unclosed block '{'"}
	}
	return map[string]any{
		"valid":   true,
		"method":  "syntax_basic",
		"warning": "主机未安装 Caddy CLI 且 Admin API 不可达，仅执行基础括号语法校验。",
	}
}

func FormatCaddyfileText(db *database.Database, caddyfileText string) map[string]any {
	cfg := getCaddySettings(db)
	binPath, err := exec.LookPath(cfg.Binary)
	if err != nil || binPath == "" {
		return map[string]any{"ok": false, "formatted": caddyfileText, "error": "未找到 caddy 命令，无法自动格式化。"}
	}
	res := sudo.RunPrivileged([]string{binPath, "fmt", "-"}, nil, caddyfileText, nil, 8*time.Second)
	if res.ExitCode == 0 {
		return map[string]any{"ok": true, "formatted": res.Stdout}
	}
	errTxt := strings.TrimSpace(res.Stderr)
	if errTxt == "" {
		errTxt = strings.TrimSpace(res.Stdout)
	}
	return map[string]any{"ok": false, "formatted": caddyfileText, "error": errTxt}
}

func ReloadCaddyService(db *database.Database, sudoCtx *sudo.Context) (map[string]any, error) {
	cfg := getCaddySettings(db)
	if err := requireCaddyWriteAccess(cfg.CaddyfilePath, sudoCtx); err != nil {
		return nil, err
	}

	reloadErr := ""
	if binPath, err := exec.LookPath(cfg.Binary); err == nil && binPath != "" {
		if _, err := os.Stat(cfg.CaddyfilePath); err == nil {
			cmd := []string{binPath, "reload", "--config", cfg.CaddyfilePath, "--adapter", "caddyfile", "--force"}
			adminAddr := strings.TrimPrefix(strings.TrimPrefix(cfg.AdminURL, "http://"), "https://")
			if adminAddr != "" && adminAddr != "localhost:2019" && adminAddr != "127.0.0.1:2019" {
				cmd = append(cmd, "--address", adminAddr)
			}
			res := sudo.RunPrivileged(cmd, sudoCtx, "", nil, 15*time.Second)
			if res.ExitCode == 0 {
				return map[string]any{"ok": true, "method": "caddy_reload", "message": fmt.Sprintf("已通过 caddy reload 重载 %s。", cfg.CaddyfilePath)}, nil
			}
			reloadErr = strings.TrimSpace(res.Stderr)
			if reloadErr == "" {
				reloadErr = strings.TrimSpace(res.Stdout)
			}
		}
	}

	if runtime.GOOS == "linux" {
		if _, err := exec.LookPath("systemctl"); err == nil {
			res := sudo.RunPrivileged([]string{"systemctl", "reload", "caddy"}, sudoCtx, "", nil, 15*time.Second)
			if res.ExitCode == 0 {
				return map[string]any{"ok": true, "method": "systemctl_reload", "message": "已通过 systemctl reload caddy 重载配置。"}, nil
			}
			if reloadErr == "" {
				reloadErr = strings.TrimSpace(res.Stderr)
			}
		}
	}

	content, exists, readable, _ := readCaddyfileText(cfg.CaddyfilePath, sudoCtx)
	if readable && exists {
		client, base := newCaddyHTTPClient(cfg.AdminURL, 8*time.Second)
		req, err := http.NewRequest(http.MethodPost, base+"/load", bytes.NewBufferString(content))
		if err == nil {
			req.Header.Set("Content-Type", "text/caddyfile")
			if resp, err := client.Do(req); err == nil {
				body, _ := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				if resp.StatusCode == 200 {
					return map[string]any{"ok": true, "method": "admin_api_load", "message": "已通过 Caddy Admin API 热加载最新配置。"}, nil
				}
				if reloadErr == "" {
					reloadErr = string(body)
				}
			} else if reloadErr == "" {
				reloadErr = err.Error()
			}
		}
	}
	if reloadErr == "" {
		reloadErr = "Caddy 重载失败，请确认 caddy 服务正在运行。"
	}
	return map[string]any{"ok": false, "method": "reload_failed", "error": reloadErr}, nil
}

func commitCaddyfileChange(
	db *database.Database,
	actor, comment, oldContent, newContent string,
	sudoCtx *sudo.Context,
	validate, autoReload bool,
) (map[string]any, error) {
	cfg := getCaddySettings(db)
	if err := requireCaddyWriteAccess(cfg.CaddyfilePath, sudoCtx); err != nil {
		return nil, err
	}
	if validate && strings.TrimSpace(newContent) != "" {
		v := ValidateCaddyfile(db, newContent)
		if !boolVal(v["valid"], false) {
			return nil, fmt.Errorf("Caddyfile 语法校验失败：%s", strVal(v["error"]))
		}
	}
	snapID := CreateCaddySnapshot(db, actor, oldContent, "Before: "+comment)
	if err := writeCaddyfileText(cfg.CaddyfilePath, newContent, sudoCtx); err != nil {
		return nil, err
	}
	var reloadRes map[string]any
	reloaded := false
	if autoReload {
		if r, err := ReloadCaddyService(db, sudoCtx); err == nil {
			reloadRes = r
			reloaded = boolVal(r["ok"], false)
		}
	}
	return map[string]any{
		"ok":             true,
		"caddyfile_path": cfg.CaddyfilePath,
		"snapshot_id":    snapID,
		"reloaded":       reloaded,
		"reload_result":  reloadRes,
	}, nil
}

func CreateSiteInCaddyfile(db *database.Database, siteData map[string]any, actor string, sudoCtx *sudo.Context, autoReload bool) (map[string]any, error) {
	cfg := getCaddySettings(db)
	if err := requireCaddyWriteAccess(cfg.CaddyfilePath, sudoCtx); err != nil {
		return nil, err
	}
	oldContent, _, readable, readErr := readCaddyfileText(cfg.CaddyfilePath, sudoCtx)
	if !readable {
		return nil, &ErrCaddyPermission{Msg: readErr}
	}
	var block string
	if raw := strings.TrimSpace(strVal(siteData["raw_caddyfile"])); raw != "" {
		block = raw
	} else {
		domains := trimSlice(stringSliceVal(siteData["domains"]))
		siteType := strVal(siteData["site_type"])
		if siteType == "" {
			siteType = "proxy"
		}
		if len(domains) == 0 && siteType != "raw" {
			return nil, errors.New("请至少填写一个域名或监听地址（例如 example.com 或 :8080）。")
		}
		block = strings.TrimRight(GenerateSiteCaddyfile(siteData), "\n")
	}
	written := block
	if !boolVal(siteData["enabled"], true) {
		written = commentCaddyBlock(block)
	}
	newContent := appendSiteBlock(oldContent, written)
	label := strVal(siteData["name"])
	if label == "" {
		doms := stringSliceVal(siteData["domains"])
		if len(doms) > 0 {
			label = doms[0]
		} else {
			label = "new-site"
		}
	}
	res, err := commitCaddyfileChange(db, actor, "Create site "+label, oldContent, newContent, sudoCtx, true, autoReload)
	if err != nil {
		return nil, err
	}
	state := LoadCaddyfileState(db, sudoCtx)
	sites := state["sites"].([]map[string]any)
	if len(sites) > 0 {
		res["site"] = sites[len(sites)-1]
	} else {
		res["site"] = nil
	}
	return res, nil
}

func UpdateSiteInCaddyfile(db *database.Database, siteID string, siteData map[string]any, actor string, sudoCtx *sudo.Context, autoReload bool) (map[string]any, error) {
	cfg := getCaddySettings(db)
	if err := requireCaddyWriteAccess(cfg.CaddyfilePath, sudoCtx); err != nil {
		return nil, err
	}
	oldContent, _, readable, readErr := readCaddyfileText(cfg.CaddyfilePath, sudoCtx)
	if !readable {
		return nil, &ErrCaddyPermission{Msg: readErr}
	}
	parsed := ParseCaddyfile(oldContent)
	var target map[string]any
	for _, s := range parsed["sites"].([]map[string]any) {
		if strVal(s["id"]) == siteID {
			target = s
			break
		}
	}
	if target == nil {
		return nil, &ErrCaddyNotFound{Msg: fmt.Sprintf("未在 %s 中找到目标站点，文件可能已被外部修改，请刷新后重试。", cfg.CaddyfilePath)}
	}

	editMode := strings.ToLower(strings.TrimSpace(strVal(siteData["edit_mode"])))
	rawOverride := strings.TrimSpace(strings.ReplaceAll(strVal(siteData["raw_caddyfile"]), "\r\n", "\n"))
	toggleOnly := boolVal(siteData["toggle_only"], false)

	var block string
	switch {
	case toggleOnly:
		block = strings.Trim(strVal(target["caddyfile_content"]), "\n")
	case editMode == "raw" || rawOverride != "":
		if rawOverride == "" {
			return nil, errors.New("站点 Caddyfile 内容不能为空。")
		}
		block = rawOverride
	default:
		domains := trimSlice(stringSliceVal(siteData["domains"]))
		siteType := strVal(siteData["site_type"])
		if siteType == "" {
			siteType = "proxy"
		}
		if len(domains) == 0 && siteType != "raw" {
			return nil, errors.New("请至少填写一个域名或监听地址。")
		}
		block = strings.TrimRight(GenerateSiteCaddyfile(siteData), "\n")
	}

	enabled := boolVal(siteData["enabled"], boolVal(target["enabled"], true))
	written := block
	if !enabled {
		written = commentCaddyBlock(block)
	}
	newContent := replaceLineSpan(oldContent, intVal(target["start_line"], 0), intVal(target["end_line"], 0), &written)

	res, err := commitCaddyfileChange(db, actor, "Update site "+strVal(target["name"]), oldContent, newContent, sudoCtx, true, autoReload)
	if err != nil {
		return nil, err
	}
	state := LoadCaddyfileState(db, sudoCtx)
	sites := state["sites"].([]map[string]any)
	idx := intVal(target["index"], 0)
	if idx >= 0 && idx < len(sites) {
		res["site"] = sites[idx]
	} else {
		res["site"] = nil
	}
	return res, nil
}

func DeleteSiteInCaddyfile(db *database.Database, siteID, actor string, sudoCtx *sudo.Context, autoReload bool) (map[string]any, error) {
	cfg := getCaddySettings(db)
	if err := requireCaddyWriteAccess(cfg.CaddyfilePath, sudoCtx); err != nil {
		return nil, err
	}
	oldContent, _, readable, readErr := readCaddyfileText(cfg.CaddyfilePath, sudoCtx)
	if !readable {
		return nil, &ErrCaddyPermission{Msg: readErr}
	}
	parsed := ParseCaddyfile(oldContent)
	var target map[string]any
	for _, s := range parsed["sites"].([]map[string]any) {
		if strVal(s["id"]) == siteID {
			target = s
			break
		}
	}
	if target == nil {
		return nil, &ErrCaddyNotFound{Msg: fmt.Sprintf("未找到站点 %s", siteID)}
	}
	newContent := replaceLineSpan(oldContent, intVal(target["start_line"], 0), intVal(target["end_line"], 0), nil)
	return commitCaddyfileChange(db, actor, "Delete site "+strVal(target["name"]), oldContent, newContent, sudoCtx, true, autoReload)
}

func UpdateGlobalOptionsInCaddyfile(db *database.Database, mode string, options map[string]any, rawBlock, actor string, sudoCtx *sudo.Context, autoReload bool) (map[string]any, error) {
	cfg := getCaddySettings(db)
	if err := requireCaddyWriteAccess(cfg.CaddyfilePath, sudoCtx); err != nil {
		return nil, err
	}
	oldContent, _, readable, readErr := readCaddyfileText(cfg.CaddyfilePath, sudoCtx)
	if !readable {
		return nil, &ErrCaddyPermission{Msg: readErr}
	}
	parsed := ParseCaddyfile(oldContent)

	var newGlobal string
	if strings.EqualFold(strings.TrimSpace(mode), "raw") {
		rb := strings.TrimSpace(strings.ReplaceAll(rawBlock, "\r\n", "\n"))
		if rb != "" && (!strings.HasPrefix(rb, "{") || !strings.HasSuffix(rb, "}")) {
			return nil, errors.New("全局配置块必须以 '{' 开头并以 '}' 结尾（留空则移除全局块）。")
		}
		newGlobal = rb
	} else {
		newGlobal = RenderGlobalOptions(options)
	}

	newContent := upsertGlobalBlock(oldContent, parsed, newGlobal)
	res, err := commitCaddyfileChange(db, actor, "Update Caddy global options", oldContent, newContent, sudoCtx, true, autoReload)
	if err != nil {
		return nil, err
	}
	state := LoadCaddyfileState(db, sudoCtx)
	res["global_options"] = state["global_options"]
	return res, nil
}

func SaveRawCaddyfile(db *database.Database, content, actor, comment string, sudoCtx *sudo.Context, validate, autoReload bool) (map[string]any, error) {
	cfg := getCaddySettings(db)
	if err := requireCaddyWriteAccess(cfg.CaddyfilePath, sudoCtx); err != nil {
		return nil, err
	}
	oldContent, _, readable, readErr := readCaddyfileText(cfg.CaddyfilePath, sudoCtx)
	if !readable {
		return nil, &ErrCaddyPermission{Msg: readErr}
	}
	return commitCaddyfileChange(db, actor, comment, oldContent, content, sudoCtx, validate, autoReload)
}

func ApplyCaddyConfig(db *database.Database, actor, comment string, sudoCtx *sudo.Context) (map[string]any, error) {
	cfg := getCaddySettings(db)
	if err := requireCaddyWriteAccess(cfg.CaddyfilePath, sudoCtx); err != nil {
		return nil, err
	}
	content, exists, readable, readErr := readCaddyfileText(cfg.CaddyfilePath, sudoCtx)
	if !readable {
		return nil, &ErrCaddyPermission{Msg: readErr}
	}
	if !exists {
		return nil, fmt.Errorf("配置文件 %s 不存在。", cfg.CaddyfilePath)
	}
	v := ValidateCaddyfile(db, content)
	if !boolVal(v["valid"], false) {
		return map[string]any{
			"ok":     false,
			"method": "validate_failed",
			"error":  fmt.Sprintf("语法校验未通过：%s", strVal(v["error"])),
		}, nil
	}
	snapID := CreateCaddySnapshot(db, actor, content, comment)
	reloadRes, err := ReloadCaddyService(db, sudoCtx)
	if err != nil {
		return nil, err
	}
	reloadRes["snapshot_id"] = snapID
	reloadRes["caddyfile_path"] = cfg.CaddyfilePath
	return reloadRes, nil
}

func RollbackCaddySnapshot(db *database.Database, snapshotID int64, actor string, sudoCtx *sudo.Context, autoReload bool) (map[string]any, error) {
	cfg := getCaddySettings(db)
	if err := requireCaddyWriteAccess(cfg.CaddyfilePath, sudoCtx); err != nil {
		return nil, err
	}
	var restored string
	if err := db.SQL().QueryRow("SELECT caddyfile_bundle FROM caddy_snapshots WHERE id = ?", snapshotID).Scan(&restored); err != nil {
		return nil, &ErrCaddyNotFound{Msg: "快照不存在"}
	}
	oldContent, _, _, _ := readCaddyfileText(cfg.CaddyfilePath, sudoCtx)
	res, err := commitCaddyfileChange(db, actor, fmt.Sprintf("Rollback to snapshot #%d", snapshotID), oldContent, restored, sudoCtx, false, autoReload)
	if err != nil {
		return nil, err
	}
	parsed := ParseCaddyfile(restored)
	res["restored_sites"] = len(parsed["sites"].([]map[string]any))
	return res, nil
}

func GetLiveCaddyConfig(db *database.Database) map[string]any {
	cfg := getCaddySettings(db)
	client, base := newCaddyHTTPClient(cfg.AdminURL, 4*time.Second)
	resp, err := client.Get(base + "/config/")
	if err != nil {
		return map[string]any{"available": false, "error": err.Error(), "config": nil}
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return map[string]any{"available": false, "error": fmt.Sprintf("HTTP %d", resp.StatusCode), "config": nil}
	}
	var live any
	if err := json.NewDecoder(resp.Body).Decode(&live); err != nil {
		return map[string]any{"available": false, "error": err.Error(), "config": nil}
	}
	return map[string]any{"available": true, "config": live}
}
