package service

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/mem"

	"github.com/staredge-studio/star-panel/internal/database"
	"github.com/staredge-studio/star-panel/internal/sudo"
)

// ErrToolsPermission indicates a system-level tool mutation requires sudo elevation (HTTP 403).
type ErrToolsPermission struct {
	Msg string
}

func (e *ErrToolsPermission) Error() string { return e.Msg }

// ToolsPaths holds system config file locations (overridable in unit tests).
type ToolsPaths struct {
	PacmanMirrorlist string
	AptSourcesList   string
	AptSourcesDir    string
	YumReposDir      string
	ZypperReposDir   string
	DockerProxyDrop  string
	DockerDaemonJSON string
	SystemProxyFile  string
	HostsFile        string
	ResolvConf       string
	SysctlSwapFile   string
}

// DefaultToolsPaths can be overridden in tests to avoid touching host system files.
var DefaultToolsPaths = ToolsPaths{
	PacmanMirrorlist: "/etc/pacman.d/mirrorlist",
	AptSourcesList:   "/etc/apt/sources.list",
	AptSourcesDir:    "/etc/apt/sources.list.d",
	YumReposDir:      "/etc/yum.repos.d",
	ZypperReposDir:   "/etc/zypp/repos.d",
	DockerProxyDrop:  "/etc/systemd/system/docker.service.d/http-proxy.conf",
	DockerDaemonJSON: "/etc/docker/daemon.json",
	SystemProxyFile:  "/etc/profile.d/star-panel-proxy.sh",
	HostsFile:        "/etc/hosts",
	ResolvConf:       "/etc/resolv.conf",
	SysctlSwapFile:   "/etc/sysctl.d/99-star-panel-swap.conf",
}

// ToolsPermissionFunc can be overridden in tests to verify sudo checks.
var ToolsPermissionFunc = func(sudoCtx *sudo.Context) bool {
	if runtime.GOOS == "windows" {
		return true
	}
	if sudo.IsRunningAsRoot() {
		return true
	}
	return sudoCtx != nil && sudoCtx.Active
}

func requireToolsSudo(sudoCtx *sudo.Context) error {
	if ToolsPermissionFunc(sudoCtx) {
		return nil
	}
	return &ErrToolsPermission{Msg: "修改系统级配置需要先启用 sudo 提权模式。"}
}

func toolsBackupDir(db *database.Database) string {
	dir := filepath.Join(db.DataDir, "tools_backups")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

func readTextWithSudo(path string, sudoCtx *sudo.Context) (string, bool) {
	if b, err := os.ReadFile(path); err == nil {
		return string(b), true
	}
	if sudoCtx != nil && sudoCtx.Active {
		res := sudo.RunPrivileged([]string{"cat", path}, sudoCtx, "", nil, 5*time.Second)
		if res.ExitCode == 0 {
			return res.Stdout, true
		}
	}
	return "", false
}

// ============================================================
// 1. Package & Language Mirrors
// ============================================================

type MirrorPreset struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	BaseURL     string `json:"base_url"`
	Description string `json:"description,omitempty"`
}

func systemMirrorPresets(family string) []MirrorPreset {
	switch family {
	case "arch":
		return []MirrorPreset{
			{ID: "tuna", Name: "清华大学 TUNA", BaseURL: "https://mirrors.tuna.tsinghua.edu.cn/archlinux", Description: "CERNET / 全网高速"},
			{ID: "ustc", Name: "中科大 USTC", BaseURL: "https://mirrors.ustc.edu.cn/archlinux", Description: "中科大镜像站"},
			{ID: "aliyun", Name: "阿里云 Aliyun", BaseURL: "https://mirrors.aliyun.com/archlinux", Description: "阿里云 BGP 加速"},
			{ID: "tencent", Name: "腾讯云 Tencent", BaseURL: "https://mirrors.cloud.tencent.com/archlinux", Description: "腾讯云镜像站"},
			{ID: "huawei", Name: "华为云 Huawei", BaseURL: "https://mirrors.huaweicloud.com/archlinux", Description: "华为云镜像站"},
			{ID: "sjtu", Name: "上海交大 SJTUG", BaseURL: "https://mirror.sjtu.edu.cn/archlinux", Description: "上海交通大学镜像"},
			{ID: "official", Name: "Arch 官方 GeoMirror", BaseURL: "https://geo.mirror.pkgbuild.com", Description: "官方全球就近调度"},
		}
	case "apt":
		return []MirrorPreset{
			{ID: "tuna", Name: "清华大学 TUNA", BaseURL: "https://mirrors.tuna.tsinghua.edu.cn", Description: "CERNET / 全网高速"},
			{ID: "ustc", Name: "中科大 USTC", BaseURL: "https://mirrors.ustc.edu.cn", Description: "中科大镜像站"},
			{ID: "aliyun", Name: "阿里云 Aliyun", BaseURL: "https://mirrors.aliyun.com", Description: "阿里云 BGP 加速"},
			{ID: "tencent", Name: "腾讯云 Tencent", BaseURL: "https://mirrors.cloud.tencent.com", Description: "腾讯云镜像站"},
			{ID: "huawei", Name: "华为云 Huawei", BaseURL: "https://mirrors.huaweicloud.com", Description: "华为云镜像站"},
			{ID: "official", Name: "官方源 Official", BaseURL: "OFFICIAL", Description: "Debian / Ubuntu 官方源"},
		}
	case "rpm":
		return []MirrorPreset{
			{ID: "tuna", Name: "清华大学 TUNA", BaseURL: "https://mirrors.tuna.tsinghua.edu.cn", Description: "CERNET / 全网高速"},
			{ID: "ustc", Name: "中科大 USTC", BaseURL: "https://mirrors.ustc.edu.cn", Description: "中科大镜像站"},
			{ID: "aliyun", Name: "阿里云 Aliyun", BaseURL: "https://mirrors.aliyun.com", Description: "阿里云 BGP 加速"},
			{ID: "tencent", Name: "腾讯云 Tencent", BaseURL: "https://mirrors.cloud.tencent.com", Description: "腾讯云镜像站"},
			{ID: "huawei", Name: "华为云 Huawei", BaseURL: "https://mirrors.huaweicloud.com", Description: "华为云镜像站"},
		}
	default:
		return []MirrorPreset{}
	}
}

func detectDistroCodename() string {
	raw, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return ""
	}
	for _, ln := range strings.Split(string(raw), "\n") {
		k, v, ok := strings.Cut(ln, "=")
		if !ok {
			continue
		}
		if strings.TrimSpace(k) == "VERSION_CODENAME" {
			return strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	return ""
}

func detectAptFiles() []string {
	var files []string
	// Modern DEB822 files (Debian 12+, Ubuntu 24.04+)
	if entries, err := os.ReadDir(DefaultToolsPaths.AptSourcesDir); err == nil {
		for _, e := range entries {
			name := e.Name()
			if name == "debian.sources" || name == "ubuntu.sources" {
				files = append(files, filepath.Join(DefaultToolsPaths.AptSourcesDir, name))
			}
		}
	}
	if _, err := os.Stat(DefaultToolsPaths.AptSourcesList); err == nil {
		if b, err := os.ReadFile(DefaultToolsPaths.AptSourcesList); err == nil {
			for _, ln := range strings.Split(string(b), "\n") {
				tr := strings.TrimSpace(ln)
				if tr != "" && !strings.HasPrefix(tr, "#") {
					files = append(files, DefaultToolsPaths.AptSourcesList)
					break
				}
			}
		}
		if len(files) == 0 {
			files = append(files, DefaultToolsPaths.AptSourcesList)
		}
	}
	return files
}

func detectRPMRepoFiles(manager string) []string {
	dir := DefaultToolsPaths.YumReposDir
	if manager == "zypper" {
		dir = DefaultToolsPaths.ZypperReposDir
	}
	var out []string
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".repo") {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(out)
	return out
}

func extractActiveMirrors(family string, files []string, sudoCtx *sudo.Context) ([]string, string) {
	seen := map[string]bool{}
	var mirrors []string
	var contentBuf strings.Builder

	for _, f := range files {
		txt, ok := readTextWithSudo(f, sudoCtx)
		if !ok {
			continue
		}
		if contentBuf.Len() < 16000 {
			if len(files) > 1 {
				contentBuf.WriteString("# === " + f + " ===\n")
			}
			contentBuf.WriteString(txt)
			if !strings.HasSuffix(txt, "\n") {
				contentBuf.WriteByte('\n')
			}
		}
		for _, ln := range strings.Split(txt, "\n") {
			tr := strings.TrimSpace(ln)
			if tr == "" || strings.HasPrefix(tr, "#") {
				continue
			}
			switch family {
			case "arch":
				if strings.HasPrefix(tr, "Server") && strings.Contains(tr, "=") {
					_, rhs, _ := strings.Cut(tr, "=")
					u := strings.TrimSpace(rhs)
					if u != "" && !seen[u] {
						seen[u] = true
						mirrors = append(mirrors, u)
					}
				}
			case "apt":
				if strings.HasPrefix(tr, "URIs:") {
					u := strings.TrimSpace(strings.TrimPrefix(tr, "URIs:"))
					if u != "" && !seen[u] {
						seen[u] = true
						mirrors = append(mirrors, u)
					}
				} else if strings.HasPrefix(tr, "deb ") || strings.HasPrefix(tr, "deb-src ") {
					for _, tok := range strings.Fields(tr) {
						if strings.HasPrefix(tok, "http://") || strings.HasPrefix(tok, "https://") {
							if !seen[tok] {
								seen[tok] = true
								mirrors = append(mirrors, tok)
							}
							break
						}
					}
				}
			case "rpm":
				if strings.HasPrefix(strings.ToLower(tr), "baseurl=") {
					u := strings.TrimSpace(tr[len("baseurl="):])
					if u != "" && !seen[u] {
						seen[u] = true
						mirrors = append(mirrors, u)
					}
				}
			}
		}
	}
	if len(mirrors) > 10 {
		mirrors = mirrors[:10]
	}
	return mirrors, contentBuf.String()
}

type LangMirrorPreset struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

func userHomeDirSafe() string {
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return h
	}
	return "."
}

func detectLangMirrors() []map[string]any {
	home := userHomeDirSafe()
	var items []map[string]any

	// 1. pip
	pipPath := filepath.Join(home, ".config", "pip", "pip.conf")
	if runtime.GOOS == "windows" {
		if appData := os.Getenv("APPDATA"); appData != "" {
			pipPath = filepath.Join(appData, "pip", "pip.ini")
		}
	}
	pipURL := ""
	if b, err := os.ReadFile(pipPath); err == nil {
		for _, ln := range strings.Split(string(b), "\n") {
			tr := strings.TrimSpace(ln)
			if strings.HasPrefix(strings.ToLower(tr), "index-url") && strings.Contains(tr, "=") {
				_, v, _ := strings.Cut(tr, "=")
				pipURL = strings.TrimSpace(v)
				break
			}
		}
	}
	pipPresets := []LangMirrorPreset{
		{ID: "official", Name: "PyPI 官方", URL: "https://pypi.org/simple"},
		{ID: "tuna", Name: "清华大学 TUNA", URL: "https://pypi.tuna.tsinghua.edu.cn/simple"},
		{ID: "ustc", Name: "中科大 USTC", URL: "https://pypi.mirrors.ustc.edu.cn/simple"},
		{ID: "aliyun", Name: "阿里云 Aliyun", URL: "https://mirrors.aliyun.com/pypi/simple/"},
		{ID: "tencent", Name: "腾讯云 Tencent", URL: "https://mirrors.cloud.tencent.com/pypi/simple"},
	}
	items = append(items, map[string]any{
		"id":             "pip",
		"name":           "Python pip",
		"installed":      hasCmd("pip") || hasCmd("pip3") || hasCmd("python3"),
		"config_path":    pipPath,
		"current_url":    pipURL,
		"current_preset": matchLangPreset(pipURL, pipPresets),
		"presets":        pipPresets,
	})

	// 2. uv
	uvPath := filepath.Join(home, ".config", "uv", "uv.toml")
	if runtime.GOOS == "windows" {
		if appData := os.Getenv("APPDATA"); appData != "" {
			uvPath = filepath.Join(appData, "uv", "uv.toml")
		}
	}
	uvURL := ""
	if b, err := os.ReadFile(uvPath); err == nil {
		for _, ln := range strings.Split(string(b), "\n") {
			tr := strings.TrimSpace(ln)
			if strings.HasPrefix(tr, "url") && strings.Contains(tr, "=") {
				_, v, _ := strings.Cut(tr, "=")
				uvURL = strings.Trim(strings.TrimSpace(v), `"'`)
				break
			}
		}
	}
	uvPresets := []LangMirrorPreset{
		{ID: "official", Name: "PyPI 官方", URL: "https://pypi.org/simple"},
		{ID: "tuna", Name: "清华大学 TUNA", URL: "https://pypi.tuna.tsinghua.edu.cn/simple"},
		{ID: "ustc", Name: "中科大 USTC", URL: "https://pypi.mirrors.ustc.edu.cn/simple"},
		{ID: "aliyun", Name: "阿里云 Aliyun", URL: "https://mirrors.aliyun.com/pypi/simple/"},
		{ID: "tencent", Name: "腾讯云 Tencent", URL: "https://mirrors.cloud.tencent.com/pypi/simple"},
	}
	items = append(items, map[string]any{
		"id":             "uv",
		"name":           "Python uv",
		"installed":      hasCmd("uv"),
		"config_path":    uvPath,
		"current_url":    uvURL,
		"current_preset": matchLangPreset(uvURL, uvPresets),
		"presets":        uvPresets,
	})

	// 3. npm / pnpm
	npmPath := filepath.Join(home, ".npmrc")
	npmURL := ""
	if b, err := os.ReadFile(npmPath); err == nil {
		for _, ln := range strings.Split(string(b), "\n") {
			tr := strings.TrimSpace(ln)
			if strings.HasPrefix(tr, "registry=") {
				npmURL = strings.TrimSpace(strings.TrimPrefix(tr, "registry="))
				break
			}
		}
	}
	npmPresets := []LangMirrorPreset{
		{ID: "official", Name: "npm 官方", URL: "https://registry.npmjs.org/"},
		{ID: "npmmirror", Name: "淘宝 npmmirror", URL: "https://registry.npmmirror.com/"},
		{ID: "tencent", Name: "腾讯云 Tencent", URL: "https://mirrors.cloud.tencent.com/npm/"},
		{ID: "huawei", Name: "华为云 Huawei", URL: "https://repo.huaweicloud.com/repository/npm/"},
	}
	items = append(items, map[string]any{
		"id":             "npm",
		"name":           "Node npm / pnpm",
		"installed":      hasCmd("npm") || hasCmd("pnpm") || hasCmd("node"),
		"config_path":    npmPath,
		"current_url":    npmURL,
		"current_preset": matchLangPreset(npmURL, npmPresets),
		"presets":        npmPresets,
	})

	// 4. Go GOPROXY
	goEnvPath := filepath.Join(home, ".config", "go", "env")
	goProxyURL := ""
	if hasCmd("go") {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if out, err := exec.CommandContext(ctx, "go", "env", "GOPROXY").Output(); err == nil {
			goProxyURL = strings.TrimSpace(string(out))
		}
		cancel()
	}
	if goProxyURL == "" {
		if b, err := os.ReadFile(goEnvPath); err == nil {
			for _, ln := range strings.Split(string(b), "\n") {
				tr := strings.TrimSpace(ln)
				if strings.HasPrefix(tr, "GOPROXY=") {
					goProxyURL = strings.TrimSpace(strings.TrimPrefix(tr, "GOPROXY="))
					break
				}
			}
		}
	}
	goPresets := []LangMirrorPreset{
		{ID: "official", Name: "Go 官方 proxy.golang.org", URL: "https://proxy.golang.org,direct"},
		{ID: "goproxy-cn", Name: "七牛云 goproxy.cn", URL: "https://goproxy.cn,direct"},
		{ID: "aliyun", Name: "阿里云 Aliyun", URL: "https://mirrors.aliyun.com/goproxy/,direct"},
		{ID: "goproxy-io", Name: "goproxy.io", URL: "https://goproxy.io,direct"},
	}
	items = append(items, map[string]any{
		"id":             "go",
		"name":           "Go (GOPROXY)",
		"installed":      hasCmd("go"),
		"config_path":    goEnvPath,
		"current_url":    goProxyURL,
		"current_preset": matchLangPreset(goProxyURL, goPresets),
		"presets":        goPresets,
	})

	// 5. Cargo (Rust)
	cargoPath := filepath.Join(home, ".cargo", "config.toml")
	cargoURL := ""
	if b, err := os.ReadFile(cargoPath); err == nil {
		for _, ln := range strings.Split(string(b), "\n") {
			tr := strings.TrimSpace(ln)
			if strings.HasPrefix(tr, "registry") && strings.Contains(tr, "=") {
				_, v, _ := strings.Cut(tr, "=")
				cargoURL = strings.Trim(strings.TrimSpace(v), `"'`)
				break
			}
		}
	}
	cargoPresets := []LangMirrorPreset{
		{ID: "official", Name: "crates.io 官方", URL: "https://github.com/rust-lang/crates.io-index"},
		{ID: "rsproxy", Name: "字节跳动 RsProxy (sparse)", URL: "sparse+https://rsproxy.cn/index/"},
		{ID: "ustc", Name: "中科大 USTC (sparse)", URL: "sparse+https://mirrors.ustc.edu.cn/crates.io-index/"},
		{ID: "tuna", Name: "清华大学 TUNA (sparse)", URL: "sparse+https://mirrors.tuna.tsinghua.edu.cn/crates.io-index/"},
		{ID: "sjtu", Name: "上海交大 SJTUG (sparse)", URL: "sparse+https://mirrors.sjtug.sjtu.edu.cn/crates.io-index/"},
	}
	items = append(items, map[string]any{
		"id":             "cargo",
		"name":           "Rust Cargo",
		"installed":      hasCmd("cargo"),
		"config_path":    cargoPath,
		"current_url":    cargoURL,
		"current_preset": matchLangPreset(cargoURL, cargoPresets),
		"presets":        cargoPresets,
	})

	return items
}

func matchLangPreset(cur string, presets []LangMirrorPreset) string {
	norm := strings.TrimRight(strings.TrimSpace(cur), "/")
	if norm == "" {
		return "official"
	}
	for _, p := range presets {
		if strings.TrimRight(p.URL, "/") == norm {
			return p.ID
		}
	}
	return "custom"
}

func systemBackupMetaPath(db *database.Database, family string) string {
	return filepath.Join(toolsBackupDir(db), "mirror_"+family+"_backup.json")
}

type mirrorBackupBundle struct {
	Family    string            `json:"family"`
	CreatedAt float64           `json:"created_at"`
	Files     map[string]string `json:"files"`
}

// GetToolsMirrors returns system package manager mirror state & user language mirror state.
func GetToolsMirrors(db *database.Database, sudoCtx *sudo.Context) map[string]any {
	distro := DetectDistroAndPM()
	family := strVal(distro["family"])
	manager := strVal(distro["manager"])
	distro["codename"] = detectDistroCodename()

	var cfgFiles []string
	supported := false
	switch family {
	case "arch":
		supported = true
		cfgFiles = []string{DefaultToolsPaths.PacmanMirrorlist}
	case "apt":
		supported = true
		cfgFiles = detectAptFiles()
	case "rpm":
		supported = true
		cfgFiles = detectRPMRepoFiles(manager)
	}

	activeMirrors, curContent := extractActiveMirrors(family, cfgFiles, sudoCtx)
	hasBackup := false
	var backupTime float64
	if b, err := os.ReadFile(systemBackupMetaPath(db, family)); err == nil {
		var bundle mirrorBackupBundle
		if json.Unmarshal(b, &bundle) == nil && len(bundle.Files) > 0 {
			hasBackup = true
			backupTime = bundle.CreatedAt
		}
	}

	return map[string]any{
		"can_write_system": ToolsPermissionFunc(sudoCtx),
		"distro":           distro,
		"system": map[string]any{
			"supported":       supported,
			"family":          family,
			"manager":         manager,
			"config_files":    cfgFiles,
			"active_mirrors":  activeMirrors,
			"current_content": curContent,
			"has_backup":      hasBackup,
			"backup_time":     backupTime,
			"presets":         systemMirrorPresets(family),
		},
		"languages": detectLangMirrors(),
	}
}

func validateHTTPURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return "", nil
	}
	parsed, err := url.Parse(u)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https" && parsed.Scheme != "socks5" && parsed.Scheme != "socks5h") || parsed.Host == "" {
		return "", fmt.Errorf("无效的 URL 地址: %s", u)
	}
	return u, nil
}

func ensureSystemMirrorBackup(db *database.Database, family string, files []string, sudoCtx *sudo.Context) error {
	bPath := systemBackupMetaPath(db, family)
	if _, err := os.Stat(bPath); err == nil {
		return nil // Keep original pre-panel backup intact
	}
	bundle := mirrorBackupBundle{
		Family:    family,
		CreatedAt: float64(time.Now().Unix()),
		Files:     map[string]string{},
	}
	for _, f := range files {
		if txt, ok := readTextWithSudo(f, sudoCtx); ok {
			bundle.Files[f] = txt
		}
	}
	if len(bundle.Files) == 0 {
		return nil
	}
	raw, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(bPath, raw, 0o600)
}

var (
	aptHostRe  = regexp.MustCompile(`https?://[^/\s]+/(debian-security|debian|ubuntu|ubuntu-ports|kali)`)
	rpmHostRe  = regexp.MustCompile(`https?://[^/\s]+/(centos|centos-vault|rocky|almalinux|fedora|epel|opensuse)`)
)

// ApplySystemMirror updates the Linux distro package manager mirror safely with backup.
func ApplySystemMirror(db *database.Database, presetID, customURL string, syncAfter bool, sudoCtx *sudo.Context) (map[string]any, error) {
	if err := requireToolsSudo(sudoCtx); err != nil {
		return nil, err
	}
	distro := DetectDistroAndPM()
	family := strVal(distro["family"])
	manager := strVal(distro["manager"])
	distroID := strVal(distro["distro_id"])

	targetBase := strings.TrimRight(strings.TrimSpace(customURL), "/")
	if targetBase == "" {
		for _, p := range systemMirrorPresets(family) {
			if p.ID == presetID {
				targetBase = strings.TrimRight(p.BaseURL, "/")
				break
			}
		}
	}
	if targetBase == "" {
		return nil, errors.New("请选择镜像源预设或填写自定义镜像地址。")
	}
	if targetBase != "OFFICIAL" {
		if _, err := validateHTTPURL(targetBase); err != nil {
			return nil, err
		}
	}

	var updatedFiles []string
	switch family {
	case "arch":
		f := DefaultToolsPaths.PacmanMirrorlist
		if err := ensureSystemMirrorBackup(db, family, []string{f}, sudoCtx); err != nil {
			return nil, err
		}
		serverURL := targetBase
		if !strings.Contains(serverURL, "$repo") {
			serverURL = strings.TrimRight(serverURL, "/") + "/$repo/os/$arch"
		}
		header := fmt.Sprintf("# Managed by Star Panel (%s)\nServer = %s\n", time.Now().Format(time.RFC3339), serverURL)
		if err := sudo.WritePrivilegedText(f, header, sudoCtx); err != nil {
			return nil, err
		}
		updatedFiles = append(updatedFiles, f)

	case "apt":
		files := detectAptFiles()
		if len(files) == 0 {
			return nil, errors.New("未检测到 /etc/apt/sources.list 或 DEB822 .sources 文件。")
		}
		if err := ensureSystemMirrorBackup(db, family, files, sudoCtx); err != nil {
			return nil, err
		}
		replacementBase := targetBase
		if replacementBase == "OFFICIAL" {
			if distroID == "ubuntu" {
				replacementBase = "http://archive.ubuntu.com"
			} else {
				replacementBase = "https://deb.debian.org"
			}
		}
		for _, f := range files {
			oldTxt, ok := readTextWithSudo(f, sudoCtx)
			if !ok {
				continue
			}
			newTxt := aptHostRe.ReplaceAllStringFunc(oldTxt, func(match string) string {
				sub := aptHostRe.FindStringSubmatch(match)
				if len(sub) < 2 {
					return match
				}
				repoPath := sub[1]
				if targetBase == "OFFICIAL" && repoPath == "debian-security" {
					return "https://security.debian.org/debian-security"
				}
				return replacementBase + "/" + repoPath
			})
			if newTxt != oldTxt {
				if err := sudo.WritePrivilegedText(f, newTxt, sudoCtx); err != nil {
					return nil, err
				}
				updatedFiles = append(updatedFiles, f)
			}
		}

	case "rpm":
		files := detectRPMRepoFiles(manager)
		if len(files) == 0 {
			return nil, errors.New("未检测到 RPM .repo 仓库配置文件。")
		}
		if err := ensureSystemMirrorBackup(db, family, files, sudoCtx); err != nil {
			return nil, err
		}
		for _, f := range files {
			oldTxt, ok := readTextWithSudo(f, sudoCtx)
			if !ok {
				continue
			}
			lines := strings.Split(oldTxt, "\n")
			changed := false
			for i, ln := range lines {
				tr := strings.TrimSpace(ln)
				low := strings.ToLower(tr)
				if strings.HasPrefix(low, "mirrorlist=") || strings.HasPrefix(low, "metalink=") {
					lines[i] = "# " + ln
					changed = true
					continue
				}
				if strings.HasPrefix(low, "#baseurl=") || strings.HasPrefix(low, "# baseurl=") || strings.HasPrefix(low, "baseurl=") {
					uncommented := strings.TrimLeft(tr, "# ")
					replaced := rpmHostRe.ReplaceAllString(uncommented, targetBase+"/$1")
					if replaced != uncommented {
						lines[i] = replaced
						changed = true
					}
				}
			}
			if changed {
				if err := sudo.WritePrivilegedText(f, strings.Join(lines, "\n"), sudoCtx); err != nil {
					return nil, err
				}
				updatedFiles = append(updatedFiles, f)
			}
		}
	default:
		return nil, fmt.Errorf("当前系统 (%s) 暂不支持自动切换系统包管理器镜像源。", family)
	}

	syncOutput := ""
	if syncAfter {
		var cmd []string
		switch manager {
		case "pacman":
			cmd = []string{"pacman", "-Sy", "--noconfirm"}
		case "apt":
			cmd = []string{"apt-get", "update"}
		case "dnf":
			cmd = []string{"dnf", "makecache"}
		case "yum":
			cmd = []string{"yum", "makecache"}
		case "zypper":
			cmd = []string{"zypper", "--non-interactive", "refresh"}
		}
		if len(cmd) > 0 {
			res := sudo.RunPrivileged(cmd, sudoCtx, "", nil, 90*time.Second)
			syncOutput = strings.TrimSpace(res.Stdout + "\n" + res.Stderr)
		}
	}

	return map[string]any{
		"ok":            true,
		"family":        family,
		"updated_files": updatedFiles,
		"target_base":   targetBase,
		"sync_output":   syncOutput,
	}, nil
}

// RestoreSystemMirror restores the pre-panel mirror backup for the host distro.
func RestoreSystemMirror(db *database.Database, sudoCtx *sudo.Context) (map[string]any, error) {
	if err := requireToolsSudo(sudoCtx); err != nil {
		return nil, err
	}
	distro := DetectDistroAndPM()
	family := strVal(distro["family"])
	raw, err := os.ReadFile(systemBackupMetaPath(db, family))
	if err != nil {
		return nil, errors.New("未找到可恢复的系统镜像源备份。")
	}
	var bundle mirrorBackupBundle
	if err := json.Unmarshal(raw, &bundle); err != nil || len(bundle.Files) == 0 {
		return nil, errors.New("镜像源备份文件已损坏或为空。")
	}
	var restored []string
	for path, content := range bundle.Files {
		if err := sudo.WritePrivilegedText(path, content, sudoCtx); err != nil {
			return nil, err
		}
		restored = append(restored, path)
	}
	sort.Strings(restored)
	return map[string]any{"ok": true, "restored_files": restored}, nil
}

// ApplyLanguageMirror configures pip / uv / npm / go / cargo mirror for the current user (no sudo needed).
func ApplyLanguageMirror(tool, presetID, customURL string) (map[string]any, error) {
	home := userHomeDirSafe()
	tool = strings.ToLower(strings.TrimSpace(tool))
	rawURL := strings.TrimSpace(customURL)

	all := detectLangMirrors()
	var presets []LangMirrorPreset
	for _, it := range all {
		if strVal(it["id"]) == tool {
			if ps, ok := it["presets"].([]LangMirrorPreset); ok {
				presets = ps
			}
			break
		}
	}
	if len(presets) == 0 {
		return nil, fmt.Errorf("不支持的语言包管理器: %s", tool)
	}

	isReset := presetID == "official" || presetID == "reset"
	if rawURL == "" && !isReset {
		for _, p := range presets {
			if p.ID == presetID {
				rawURL = p.URL
				break
			}
		}
	}
	if !isReset && rawURL == "" {
		return nil, errors.New("请选择预设镜像源或输入自定义地址。")
	}

	switch tool {
	case "pip":
		pipPath := filepath.Join(home, ".config", "pip", "pip.conf")
		if runtime.GOOS == "windows" {
			if appData := os.Getenv("APPDATA"); appData != "" {
				pipPath = filepath.Join(appData, "pip", "pip.ini")
			}
		}
		if isReset {
			_ = removeINIKey(pipPath, "index-url")
			return map[string]any{"ok": true, "tool": tool, "config_path": pipPath, "url": ""}, nil
		}
		if _, err := validateHTTPURL(rawURL); err != nil {
			return nil, err
		}
		u, _ := url.Parse(rawURL)
		content := fmt.Sprintf("[global]\nindex-url = %s\ntrusted-host = %s\n", rawURL, u.Hostname())
		if err := writeUserFilePreserve(pipPath, content); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "tool": tool, "config_path": pipPath, "url": rawURL}, nil

	case "uv":
		uvPath := filepath.Join(home, ".config", "uv", "uv.toml")
		if runtime.GOOS == "windows" {
			if appData := os.Getenv("APPDATA"); appData != "" {
				uvPath = filepath.Join(appData, "uv", "uv.toml")
			}
		}
		if isReset {
			_ = os.Remove(uvPath)
			return map[string]any{"ok": true, "tool": tool, "config_path": uvPath, "url": ""}, nil
		}
		if _, err := validateHTTPURL(rawURL); err != nil {
			return nil, err
		}
		content := fmt.Sprintf("[[index]]\nurl = %q\ndefault = true\n", rawURL)
		if err := writeUserFilePreserve(uvPath, content); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "tool": tool, "config_path": uvPath, "url": rawURL}, nil

	case "npm":
		npmPath := filepath.Join(home, ".npmrc")
		var kept []string
		if b, err := os.ReadFile(npmPath); err == nil {
			for _, ln := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
				tr := strings.TrimSpace(ln)
				if tr == "" || strings.HasPrefix(tr, "registry=") {
					continue
				}
				kept = append(kept, ln)
			}
		}
		if !isReset {
			if _, err := validateHTTPURL(rawURL); err != nil {
				return nil, err
			}
			kept = append(kept, "registry="+rawURL)
		}
		out := ""
		if len(kept) > 0 {
			out = strings.Join(kept, "\n") + "\n"
		}
		if err := writeUserFilePreserve(npmPath, out); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "tool": tool, "config_path": npmPath, "url": rawURL}, nil

	case "go":
		targetVal := rawURL
		if isReset {
			targetVal = "https://proxy.golang.org,direct"
		}
		if hasCmd("go") {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			out, err := exec.CommandContext(ctx, "go", "env", "-w", "GOPROXY="+targetVal).CombinedOutput()
			cancel()
			if err != nil {
				return nil, fmt.Errorf("go env -w 失败: %s", strings.TrimSpace(string(out)))
			}
		} else {
			goEnvPath := filepath.Join(home, ".config", "go", "env")
			var kept []string
			if b, err := os.ReadFile(goEnvPath); err == nil {
				for _, ln := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
					if strings.TrimSpace(ln) == "" || strings.HasPrefix(strings.TrimSpace(ln), "GOPROXY=") {
						continue
					}
					kept = append(kept, ln)
				}
			}
			kept = append(kept, "GOPROXY="+targetVal)
			if err := writeUserFilePreserve(goEnvPath, strings.Join(kept, "\n")+"\n"); err != nil {
				return nil, err
			}
		}
		return map[string]any{"ok": true, "tool": tool, "url": targetVal}, nil

	case "cargo":
		cargoPath := filepath.Join(home, ".cargo", "config.toml")
		const beginMark = "# >>> star-panel cargo mirror >>>"
		const endMark = "# <<< star-panel cargo mirror <<<"
		existing := ""
		if b, err := os.ReadFile(cargoPath); err == nil {
			existing = stripMarkedBlock(string(b), beginMark, endMark)
		}
		if isReset {
			if strings.TrimSpace(existing) == "" {
				_ = os.Remove(cargoPath)
			} else if err := writeUserFilePreserve(cargoPath, strings.TrimSpace(existing)+"\n"); err != nil {
				return nil, err
			}
			return map[string]any{"ok": true, "tool": tool, "config_path": cargoPath, "url": ""}, nil
		}
		block := fmt.Sprintf("%s\n[source.crates-io]\nreplace-with = 'star-panel-mirror'\n\n[source.star-panel-mirror]\nregistry = %q\n%s\n", beginMark, rawURL, endMark)
		finalTxt := block
		if strings.TrimSpace(existing) != "" {
			finalTxt = strings.TrimRight(existing, "\n") + "\n\n" + block
		}
		if err := writeUserFilePreserve(cargoPath, finalTxt); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "tool": tool, "config_path": cargoPath, "url": rawURL}, nil
	}
	return nil, errors.New("unsupported tool")
}

func writeUserFilePreserve(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func removeINIKey(path, key string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var kept []string
	lowKey := strings.ToLower(key)
	for _, ln := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		tr := strings.ToLower(strings.TrimSpace(ln))
		if strings.HasPrefix(tr, lowKey) && strings.Contains(tr, "=") {
			continue
		}
		if strings.HasPrefix(tr, "trusted-host") && strings.Contains(tr, "=") {
			continue
		}
		kept = append(kept, ln)
	}
	return os.WriteFile(path, []byte(strings.Join(kept, "\n")), 0o644)
}

func stripMarkedBlock(text, beginMark, endMark string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var out []string
	skip := false
	for _, ln := range lines {
		if strings.TrimSpace(ln) == beginMark {
			skip = true
			continue
		}
		if strings.TrimSpace(ln) == endMark {
			skip = false
			continue
		}
		if !skip {
			out = append(out, ln)
		}
	}
	return strings.Join(out, "\n")
}

// BenchmarkMirrors tests latency to major mirror sites concurrently.
func BenchmarkMirrors() map[string]any {
	targets := []struct {
		ID   string
		Name string
		URL  string
	}{
		{"tuna", "清华大学 TUNA", "https://mirrors.tuna.tsinghua.edu.cn/"},
		{"ustc", "中科大 USTC", "https://mirrors.ustc.edu.cn/"},
		{"aliyun", "阿里云 Aliyun", "https://mirrors.aliyun.com/"},
		{"tencent", "腾讯云 Tencent", "https://mirrors.cloud.tencent.com/"},
		{"huawei", "华为云 Huawei", "https://mirrors.huaweicloud.com/"},
		{"sjtu", "上海交大 SJTUG", "https://mirror.sjtu.edu.cn/"},
		{"npmmirror", "淘宝 npmmirror", "https://registry.npmmirror.com/"},
		{"goproxy-cn", "七牛 goproxy.cn", "https://goproxy.cn/"},
	}

	results := make([]map[string]any, len(targets))
	client := &http.Client{
		Timeout:   4 * time.Second,
		Transport: &http.Transport{Proxy: nil},
	}

	var wg sync.WaitGroup
	for i, tgt := range targets {
		wg.Add(1)
		go func(idx int, id, name, u string) {
			defer wg.Done()
			start := time.Now()
			req, _ := http.NewRequest(http.MethodHead, u, nil)
			req.Header.Set("User-Agent", "Star-Panel-Benchmark/1.0")
			resp, err := client.Do(req)
			ms := int(time.Since(start).Milliseconds())
			if err != nil {
				results[idx] = map[string]any{
					"id": id, "name": name, "url": u, "ok": false, "latency_ms": ms, "error": err.Error(),
				}
				return
			}
			_ = resp.Body.Close()
			results[idx] = map[string]any{
				"id": id, "name": name, "url": u, "ok": resp.StatusCode < 500, "status_code": resp.StatusCode, "latency_ms": ms,
			}
		}(i, tgt.ID, tgt.Name, tgt.URL)
	}
	wg.Wait()

	sort.Slice(results, func(i, j int) bool {
		oi := boolVal(results[i]["ok"], false)
		oj := boolVal(results[j]["ok"], false)
		if oi != oj {
			return oi
		}
		return intVal(results[i]["latency_ms"], 99999) < intVal(results[j]["latency_ms"], 99999)
	})

	return map[string]any{"results": results}
}

// ============================================================
// 2. Docker Proxy & Registry Mirrors
// ============================================================

var dockerMirrorPresets = []map[string]string{
	{"id": "1ms", "name": "毫秒镜像 (docker.1ms.run)", "url": "https://docker.1ms.run"},
	{"id": "xuanyuan", "name": "轩辕镜像 (docker.xuanyuan.me)", "url": "https://docker.xuanyuan.me"},
	{"id": "daocloud", "name": "DaoCloud (docker.m.daocloud.io)", "url": "https://docker.m.daocloud.io"},
	{"id": "rat", "name": "Hub Rat (hub.rat.dev)", "url": "https://hub.rat.dev"},
}

func parseDockerDropinProxy(content string) (httpProxy, httpsProxy, noProxy string) {
	re := regexp.MustCompile(`(?i)(HTTP_PROXY|HTTPS_PROXY|NO_PROXY)=([^"\s]+)`)
	for _, ln := range strings.Split(content, "\n") {
		tr := strings.TrimSpace(ln)
		if strings.HasPrefix(tr, "#") || !strings.HasPrefix(tr, "Environment=") {
			continue
		}
		for _, m := range re.FindAllStringSubmatch(tr, -1) {
			if len(m) < 3 {
				continue
			}
			k := strings.ToUpper(m[1])
			v := strings.Trim(m[2], `"'`)
			switch k {
			case "HTTP_PROXY":
				httpProxy = v
			case "HTTPS_PROXY":
				httpsProxy = v
			case "NO_PROXY":
				noProxy = v
			}
		}
	}
	return
}

// GetToolsDocker returns Docker daemon proxy, daemon.json registry mirrors, and user client proxy.
func GetToolsDocker(db *database.Database, sudoCtx *sudo.Context) map[string]any {
	installed := hasCmd("docker")
	serviceActive := false
	if runtime.GOOS == "linux" && hasCmd("systemctl") {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		out, _ := exec.CommandContext(ctx, "systemctl", "is-active", "docker").Output()
		cancel()
		serviceActive = strings.TrimSpace(string(out)) == "active"
	}

	dropContent, dropExists := readTextWithSudo(DefaultToolsPaths.DockerProxyDrop, sudoCtx)
	dHTTP, dHTTPS, dNo := parseDockerDropinProxy(dropContent)

	daemonContent, daemonExists := readTextWithSudo(DefaultToolsPaths.DockerDaemonJSON, sudoCtx)
	mirrors := make([]string, 0)
	insecure := make([]string, 0)
	if daemonExists && strings.TrimSpace(daemonContent) != "" {
		var parsed map[string]any
		if json.Unmarshal([]byte(daemonContent), &parsed) == nil {
			mirrors = stringSliceVal(parsed["registry-mirrors"])
			insecure = stringSliceVal(parsed["insecure-registries"])
		}
	}
	_, hasDaemonBackup := os.Stat(filepath.Join(toolsBackupDir(db), "docker_daemon.json.bak"))

	// User-level ~/.docker/config.json
	clientPath := filepath.Join(userHomeDirSafe(), ".docker", "config.json")
	cHTTP, cHTTPS, cNo := "", "", ""
	clientExists := false
	if b, err := os.ReadFile(clientPath); err == nil {
		clientExists = true
		var cfg map[string]any
		if json.Unmarshal(b, &cfg) == nil {
			if proxies, ok := cfg["proxies"].(map[string]any); ok {
				if def, ok := proxies["default"].(map[string]any); ok {
					cHTTP = strVal(def["httpProxy"])
					cHTTPS = strVal(def["httpsProxy"])
					cNo = strVal(def["noProxy"])
				}
			}
		}
	}

	return map[string]any{
		"installed":        installed,
		"service_active":   serviceActive,
		"can_write_system": ToolsPermissionFunc(sudoCtx),
		"daemon_proxy": map[string]any{
			"file_path":   DefaultToolsPaths.DockerProxyDrop,
			"exists":      dropExists,
			"http_proxy":  dHTTP,
			"https_proxy": dHTTPS,
			"no_proxy":    dNo,
		},
		"daemon_json": map[string]any{
			"file_path":           DefaultToolsPaths.DockerDaemonJSON,
			"exists":              daemonExists,
			"registry_mirrors":    mirrors,
			"insecure_registries": insecure,
			"raw_json":            daemonContent,
			"has_backup":          hasDaemonBackup == nil,
		},
		"client_proxy": map[string]any{
			"file_path":   clientPath,
			"exists":      clientExists,
			"http_proxy":  cHTTP,
			"https_proxy": cHTTPS,
			"no_proxy":    cNo,
		},
		"mirror_presets": dockerMirrorPresets,
	}
}

// SaveDockerDaemonProxy writes or removes the systemd drop-in proxy file for Docker daemon.
func SaveDockerDaemonProxy(httpProxy, httpsProxy, noProxy string, restartDocker bool, sudoCtx *sudo.Context) (map[string]any, error) {
	if err := requireToolsSudo(sudoCtx); err != nil {
		return nil, err
	}
	hp, err := validateHTTPURL(httpProxy)
	if err != nil {
		return nil, err
	}
	hsp, err := validateHTTPURL(httpsProxy)
	if err != nil {
		return nil, err
	}
	np := strings.TrimSpace(noProxy)
	if strings.ContainsAny(np, "\r\n\"") {
		return nil, errors.New("NO_PROXY 包含非法字符。")
	}

	dropPath := DefaultToolsPaths.DockerProxyDrop
	cleared := false
	if hp == "" && hsp == "" {
		if err := sudo.UnlinkPrivileged(dropPath, sudoCtx); err != nil {
			return nil, err
		}
		cleared = true
	} else {
		if np == "" {
			np = "localhost,127.0.0.1,.local,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16"
		}
		var sb strings.Builder
		sb.WriteString("# Managed by Star Panel\n[Service]\n")
		if hp != "" {
			sb.WriteString(fmt.Sprintf("Environment=\"HTTP_PROXY=%s\"\n", hp))
		}
		if hsp != "" {
			sb.WriteString(fmt.Sprintf("Environment=\"HTTPS_PROXY=%s\"\n", hsp))
		}
		sb.WriteString(fmt.Sprintf("Environment=\"NO_PROXY=%s\"\n", np))
		if err := sudo.WritePrivilegedText(dropPath, sb.String(), sudoCtx); err != nil {
			return nil, err
		}
	}

	restarted := false
	restartOutput := ""
	if runtime.GOOS == "linux" && hasCmd("systemctl") && strings.HasPrefix(dropPath, "/etc/systemd/system/") {
		r1 := sudo.RunPrivileged([]string{"systemctl", "daemon-reload"}, sudoCtx, "", nil, 15*time.Second)
		if restartDocker {
			r2 := sudo.RunPrivileged([]string{"systemctl", "restart", "docker"}, sudoCtx, "", nil, 45*time.Second)
			restarted = r2.ExitCode == 0
			restartOutput = strings.TrimSpace(r1.Stderr + "\n" + r2.Stdout + "\n" + r2.Stderr)
		}
	}

	return map[string]any{
		"ok":             true,
		"cleared":        cleared,
		"file_path":      dropPath,
		"restarted":      restarted,
		"restart_output": restartOutput,
	}, nil
}

// SaveDockerDaemonMirrors updates registry-mirrors and insecure-registries in /etc/docker/daemon.json while preserving other keys.
func SaveDockerDaemonMirrors(db *database.Database, mirrors, insecure []string, restartDocker bool, sudoCtx *sudo.Context) (map[string]any, error) {
	if err := requireToolsSudo(sudoCtx); err != nil {
		return nil, err
	}
	cleanMirrors := make([]string, 0, len(mirrors))
	for _, m := range mirrors {
		m = strings.TrimSpace(m)
		if m == "" {
			continue
		}
		if _, err := validateHTTPURL(m); err != nil {
			return nil, err
		}
		cleanMirrors = append(cleanMirrors, m)
	}
	cleanInsecure := make([]string, 0, len(insecure))
	for _, item := range insecure {
		item = strings.TrimSpace(item)
		if item != "" {
			cleanInsecure = append(cleanInsecure, item)
		}
	}

	daemonPath := DefaultToolsPaths.DockerDaemonJSON
	cfg := map[string]any{}
	if existing, ok := readTextWithSudo(daemonPath, sudoCtx); ok && strings.TrimSpace(existing) != "" {
		backupPath := filepath.Join(toolsBackupDir(db), "docker_daemon.json.bak")
		if _, err := os.Stat(backupPath); err != nil {
			_ = os.WriteFile(backupPath, []byte(existing), 0o600)
		}
		if err := json.Unmarshal([]byte(existing), &cfg); err != nil {
			return nil, fmt.Errorf("现有 %s JSON 格式无效: %v", daemonPath, err)
		}
	}

	if len(cleanMirrors) > 0 {
		cfg["registry-mirrors"] = cleanMirrors
	} else {
		delete(cfg, "registry-mirrors")
	}
	if len(cleanInsecure) > 0 {
		cfg["insecure-registries"] = cleanInsecure
	} else {
		delete(cfg, "insecure-registries")
	}

	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := sudo.WritePrivilegedText(daemonPath, string(raw)+"\n", sudoCtx); err != nil {
		return nil, err
	}

	restarted := false
	restartOutput := ""
	if restartDocker && runtime.GOOS == "linux" && hasCmd("systemctl") && daemonPath == "/etc/docker/daemon.json" {
		r := sudo.RunPrivileged([]string{"systemctl", "restart", "docker"}, sudoCtx, "", nil, 45*time.Second)
		restarted = r.ExitCode == 0
		restartOutput = strings.TrimSpace(r.Stdout + "\n" + r.Stderr)
	}

	return map[string]any{
		"ok":                  true,
		"file_path":           daemonPath,
		"registry_mirrors":    cleanMirrors,
		"insecure_registries": cleanInsecure,
		"restarted":           restarted,
		"restart_output":      restartOutput,
	}, nil
}

// SaveDockerClientProxy updates ~/.docker/config.json proxies.default for container runtime & docker build.
func SaveDockerClientProxy(httpProxy, httpsProxy, noProxy string) (map[string]any, error) {
	hp, err := validateHTTPURL(httpProxy)
	if err != nil {
		return nil, err
	}
	hsp, err := validateHTTPURL(httpsProxy)
	if err != nil {
		return nil, err
	}
	np := strings.TrimSpace(noProxy)

	clientPath := filepath.Join(userHomeDirSafe(), ".docker", "config.json")
	cfg := map[string]any{}
	if b, err := os.ReadFile(clientPath); err == nil && strings.TrimSpace(string(b)) != "" {
		if err := json.Unmarshal(b, &cfg); err != nil {
			return nil, fmt.Errorf("~/.docker/config.json 格式无效: %v", err)
		}
	}

	if hp == "" && hsp == "" {
		if proxies, ok := cfg["proxies"].(map[string]any); ok {
			delete(proxies, "default")
			if len(proxies) == 0 {
				delete(cfg, "proxies")
			}
		}
	} else {
		if np == "" {
			np = "localhost,127.0.0.1,.local"
		}
		proxies, ok := cfg["proxies"].(map[string]any)
		if !ok {
			proxies = map[string]any{}
		}
		def := map[string]any{"noProxy": np}
		if hp != "" {
			def["httpProxy"] = hp
		}
		if hsp != "" {
			def["httpsProxy"] = hsp
		}
		proxies["default"] = def
		cfg["proxies"] = proxies
	}

	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeUserFilePreserve(clientPath, string(raw)+"\n"); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "file_path": clientPath}, nil
}

// ============================================================
// 3. System & Shell Proxy
// ============================================================

func parseShellProxyScript(content string) (httpProxy, httpsProxy, allProxy, noProxy string) {
	re := regexp.MustCompile(`(?m)^export\s+(HTTP_PROXY|HTTPS_PROXY|ALL_PROXY|NO_PROXY)=["']?([^"'\r\n]+)["']?`)
	for _, m := range re.FindAllStringSubmatch(content, -1) {
		if len(m) < 3 {
			continue
		}
		switch m[1] {
		case "HTTP_PROXY":
			httpProxy = m[2]
		case "HTTPS_PROXY":
			httpsProxy = m[2]
		case "ALL_PROXY":
			allProxy = m[2]
		case "NO_PROXY":
			noProxy = m[2]
		}
	}
	return
}

func renderShellProxyScript(hp, hsp, ap, np string) string {
	var sb strings.Builder
	sb.WriteString("# Managed by Star Panel — Proxy Environment\n")
	if hp != "" {
		sb.WriteString(fmt.Sprintf("export HTTP_PROXY=%q\nexport http_proxy=%q\n", hp, hp))
	}
	if hsp != "" {
		sb.WriteString(fmt.Sprintf("export HTTPS_PROXY=%q\nexport https_proxy=%q\n", hsp, hsp))
	}
	if ap != "" {
		sb.WriteString(fmt.Sprintf("export ALL_PROXY=%q\nexport all_proxy=%q\n", ap, ap))
	}
	if np != "" {
		sb.WriteString(fmt.Sprintf("export NO_PROXY=%q\nexport no_proxy=%q\n", np, np))
	}
	return sb.String()
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// GetToolsProxy reads current process proxy env, user shell proxy script, and system /etc/profile.d proxy script.
func GetToolsProxy(sudoCtx *sudo.Context) map[string]any {
	home := userHomeDirSafe()
	userFile := filepath.Join(home, ".config", "star-panel", "proxy.sh")
	uContent, uExists := readTextWithSudo(userFile, nil)
	uHP, uHSP, uAP, uNP := parseShellProxyScript(uContent)

	linkedRC := make([]string, 0)
	for _, rc := range []string{".bashrc", ".zshrc", ".profile"} {
		p := filepath.Join(home, rc)
		if b, err := os.ReadFile(p); err == nil && strings.Contains(string(b), "star-panel/proxy.sh") {
			linkedRC = append(linkedRC, "~/"+rc)
		}
	}

	sysContent, sysExists := readTextWithSudo(DefaultToolsPaths.SystemProxyFile, sudoCtx)
	sHP, sHSP, sAP, sNP := parseShellProxyScript(sysContent)

	return map[string]any{
		"can_write_system": ToolsPermissionFunc(sudoCtx),
		"env_current": map[string]string{
			"http_proxy":  firstNonEmpty(os.Getenv("HTTP_PROXY"), os.Getenv("http_proxy")),
			"https_proxy": firstNonEmpty(os.Getenv("HTTPS_PROXY"), os.Getenv("https_proxy")),
			"all_proxy":   firstNonEmpty(os.Getenv("ALL_PROXY"), os.Getenv("all_proxy")),
			"no_proxy":    firstNonEmpty(os.Getenv("NO_PROXY"), os.Getenv("no_proxy")),
		},
		"user_profile": map[string]any{
			"file_path":       userFile,
			"exists":          uExists,
			"http_proxy":      uHP,
			"https_proxy":     uHSP,
			"all_proxy":       uAP,
			"no_proxy":        uNP,
			"shell_rc_linked": linkedRC,
		},
		"system_profile": map[string]any{
			"file_path":   DefaultToolsPaths.SystemProxyFile,
			"exists":      sysExists,
			"http_proxy":  sHP,
			"https_proxy": sHSP,
			"all_proxy":   sAP,
			"no_proxy":    sNP,
		},
	}
}

// SaveToolsProxy writes or clears user-level or system-level shell proxy script.
func SaveToolsProxy(scope string, enabled bool, httpProxy, httpsProxy, allProxy, noProxy string, linkShellRC bool, sudoCtx *sudo.Context) (map[string]any, error) {
	hp, err := validateHTTPURL(httpProxy)
	if err != nil {
		return nil, err
	}
	hsp, err := validateHTTPURL(httpsProxy)
	if err != nil {
		return nil, err
	}
	ap, err := validateHTTPURL(allProxy)
	if err != nil {
		return nil, err
	}
	np := strings.TrimSpace(noProxy)
	if strings.ContainsAny(np, "\r\n\"'") {
		return nil, errors.New("NO_PROXY 包含非法字符。")
	}

	if scope == "system" {
		if err := requireToolsSudo(sudoCtx); err != nil {
			return nil, err
		}
		target := DefaultToolsPaths.SystemProxyFile
		if !enabled || (hp == "" && hsp == "" && ap == "") {
			if err := sudo.UnlinkPrivileged(target, sudoCtx); err != nil {
				return nil, err
			}
			return map[string]any{"ok": true, "scope": "system", "cleared": true, "file_path": target}, nil
		}
		if np == "" {
			np = "localhost,127.0.0.1,.local,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16"
		}
		if err := sudo.WritePrivilegedText(target, renderShellProxyScript(hp, hsp, ap, np), sudoCtx); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "scope": "system", "cleared": false, "file_path": target}, nil
	}

	// User scope
	home := userHomeDirSafe()
	userFile := filepath.Join(home, ".config", "star-panel", "proxy.sh")
	const rcLine = `[ -f "$HOME/.config/star-panel/proxy.sh" ] && . "$HOME/.config/star-panel/proxy.sh" # star-panel-proxy`

	if !enabled || (hp == "" && hsp == "" && ap == "") {
		_ = os.Remove(userFile)
		for _, rc := range []string{".bashrc", ".zshrc"} {
			p := filepath.Join(home, rc)
			if b, err := os.ReadFile(p); err == nil && strings.Contains(string(b), "star-panel-proxy") {
				var kept []string
				for _, ln := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
					if strings.Contains(ln, "star-panel-proxy") {
						continue
					}
					kept = append(kept, ln)
				}
				_ = os.WriteFile(p, []byte(strings.Join(kept, "\n")), 0o644)
			}
		}
		return map[string]any{"ok": true, "scope": "user", "cleared": true, "file_path": userFile}, nil
	}

	if np == "" {
		np = "localhost,127.0.0.1,.local"
	}
	if err := writeUserFilePreserve(userFile, renderShellProxyScript(hp, hsp, ap, np)); err != nil {
		return nil, err
	}
	linked := make([]string, 0)
	if linkShellRC {
		for _, rc := range []string{".bashrc", ".zshrc"} {
			p := filepath.Join(home, rc)
			b, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			txt := string(b)
			if !strings.Contains(txt, "star-panel/proxy.sh") {
				if txt != "" && !strings.HasSuffix(txt, "\n") {
					txt += "\n"
				}
				txt += rcLine + "\n"
				_ = os.WriteFile(p, []byte(txt), 0o644)
			}
			linked = append(linked, "~/"+rc)
		}
	}
	return map[string]any{"ok": true, "scope": "user", "cleared": false, "file_path": userFile, "shell_rc_linked": linked}, nil
}

// TestProxyConnectivity performs a real HTTP probe through the given proxy URL.
func TestProxyConnectivity(proxyURL, targetURL string) map[string]any {
	tURL := strings.TrimSpace(targetURL)
	if tURL == "" {
		tURL = "https://www.google.com/generate_204"
	}
	if _, err := validateHTTPURL(tURL); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}

	tr := &http.Transport{Proxy: nil}
	pStr := strings.TrimSpace(proxyURL)
	if pStr != "" {
		if _, err := validateHTTPURL(pStr); err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		pu, _ := url.Parse(pStr)
		tr.Proxy = http.ProxyURL(pu)
	}

	client := &http.Client{Timeout: 8 * time.Second, Transport: tr}
	start := time.Now()
	req, _ := http.NewRequest(http.MethodGet, tURL, nil)
	req.Header.Set("User-Agent", "Star-Panel-ProxyTest/1.0")
	resp, err := client.Do(req)
	ms := int(time.Since(start).Milliseconds())
	if err != nil {
		return map[string]any{
			"ok":         false,
			"target_url": tURL,
			"proxy_url":  pStr,
			"latency_ms": ms,
			"error":      err.Error(),
		}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return map[string]any{
		"ok":          resp.StatusCode >= 200 && resp.StatusCode < 400,
		"status_code": resp.StatusCode,
		"target_url":  tURL,
		"proxy_url":   pStr,
		"latency_ms":  ms,
	}
}

// ============================================================
// 4. Network Diagnostics
// ============================================================

var safeHostRe = regexp.MustCompile(`^[a-zA-Z0-9._:\[\]-]{1,253}$`)

// RunNetworkDiagnostic runs TCP port probe, DNS lookup, HTTP fetch, Ping, or outbound IP check.
func RunNetworkDiagnostic(mode, target string, port int, proxyURL string) (map[string]any, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	target = strings.TrimSpace(target)

	switch mode {
	case "tcp":
		if target == "" {
			return nil, errors.New("请输入目标主机或 IP。")
		}
		host := target
		if strings.Contains(target, ":") && !strings.HasPrefix(target, "[") && strings.Count(target, ":") == 1 {
			if h, pStr, err := net.SplitHostPort(target); err == nil {
				host = h
				if p, err := strconv.Atoi(pStr); err == nil && p > 0 {
					port = p
				}
			}
		}
		if port < 1 || port > 65535 {
			port = 443
		}
		addr := net.JoinHostPort(host, strconv.Itoa(port))
		start := time.Now()
		conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
		ms := int(time.Since(start).Milliseconds())
		if err != nil {
			return map[string]any{"ok": false, "mode": "tcp", "address": addr, "latency_ms": ms, "error": err.Error()}, nil
		}
		remote := conn.RemoteAddr().String()
		_ = conn.Close()
		return map[string]any{"ok": true, "mode": "tcp", "address": addr, "remote_addr": remote, "latency_ms": ms}, nil

	case "dns":
		if target == "" || !safeHostRe.MatchString(target) {
			return nil, errors.New("请输入有效的域名。")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		r := net.DefaultResolver
		start := time.Now()
		ips, err := r.LookupIPAddr(ctx, target)
		ms := int(time.Since(start).Milliseconds())
		if err != nil {
			return map[string]any{"ok": false, "mode": "dns", "target": target, "latency_ms": ms, "error": err.Error()}, nil
		}
		v4 := make([]string, 0)
		v6 := make([]string, 0)
		for _, ip := range ips {
			if ip.IP.To4() != nil {
				v4 = append(v4, ip.IP.String())
			} else {
				v6 = append(v6, ip.IP.String())
			}
		}
		cname, _ := r.LookupCNAME(ctx, target)
		txts, _ := r.LookupTXT(ctx, target)
		mxs, _ := r.LookupMX(ctx, target)
		mxStr := make([]string, 0, len(mxs))
		for _, mx := range mxs {
			mxStr = append(mxStr, fmt.Sprintf("%d %s", mx.Pref, mx.Host))
		}
		return map[string]any{
			"ok":         true,
			"mode":       "dns",
			"target":     target,
			"latency_ms": ms,
			"a":          v4,
			"aaaa":       v6,
			"cname":      cname,
			"mx":         mxStr,
			"txt":        txts,
		}, nil

	case "http":
		if target == "" {
			return nil, errors.New("请输入目标 URL。")
		}
		if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
			target = "https://" + target
		}
		res := TestProxyConnectivity(proxyURL, target)
		res["mode"] = "http"
		return res, nil

	case "ping":
		if target == "" || !safeHostRe.MatchString(target) || strings.HasPrefix(target, "-") {
			return nil, errors.New("请输入有效的主机名或 IP。")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		var cmd *exec.Cmd
		if runtime.GOOS == "windows" {
			cmd = exec.CommandContext(ctx, "ping", "-n", "4", "-w", "2000", target)
		} else {
			cmd = exec.CommandContext(ctx, "ping", "-c", "4", "-W", "2", target)
		}
		out, err := cmd.CombinedOutput()
		return map[string]any{
			"ok":     err == nil,
			"mode":   "ping",
			"target": target,
			"output": strings.TrimSpace(string(out)),
		}, nil

	case "ip":
		fetchIP := func(pURL string) map[string]any {
			tr := &http.Transport{Proxy: nil}
			if pURL != "" {
				if pu, err := url.Parse(pURL); err == nil {
					tr.Proxy = http.ProxyURL(pu)
				}
			}
			client := &http.Client{Timeout: 6 * time.Second, Transport: tr}
			start := time.Now()
			for _, ep := range []string{"https://api.ipify.org", "https://ifconfig.me/ip", "https://icanhazip.com"} {
				req, _ := http.NewRequest(http.MethodGet, ep, nil)
				req.Header.Set("User-Agent", "curl/8.0")
				resp, err := client.Do(req)
				if err != nil {
					continue
				}
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
				_ = resp.Body.Close()
				if resp.StatusCode == 200 && strings.TrimSpace(string(body)) != "" {
					return map[string]any{
						"ok":         true,
						"ip":         strings.TrimSpace(string(body)),
						"source":     ep,
						"latency_ms": int(time.Since(start).Milliseconds()),
					}
				}
			}
			return map[string]any{"ok": false, "error": "无法获取公网出口 IP"}
		}
		res := map[string]any{
			"ok":     true,
			"mode":   "ip",
			"direct": fetchIP(""),
		}
		if strings.TrimSpace(proxyURL) != "" {
			if _, err := validateHTTPURL(proxyURL); err != nil {
				return nil, err
			}
			res["via_proxy"] = fetchIP(strings.TrimSpace(proxyURL))
		}
		return res, nil

	default:
		return nil, fmt.Errorf("不支持的诊断模式: %s", mode)
	}
}

// ============================================================
// 5. System Utilities (Hostname / Timezone / Swap / Hosts)
// ============================================================

var (
	validHostnameRe = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$`)
	validTimezoneRe = regexp.MustCompile(`^[A-Za-z0-9_/+.-]{1,64}$`)
)

// GetToolsSystem returns hostname, timezone, NTP, swap, DNS servers, and /etc/hosts.
func GetToolsSystem(sudoCtx *sudo.Context) map[string]any {
	hostname, _ := os.Hostname()
	timezone := ""
	ntpEnabled := false

	if runtime.GOOS == "linux" && hasCmd("timedatectl") {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if out, err := exec.CommandContext(ctx, "timedatectl", "show", "--property=Timezone", "--property=NTP", "--value").Output(); err == nil {
			lines := strings.Split(strings.TrimSpace(string(out)), "\n")
			if len(lines) >= 1 {
				timezone = strings.TrimSpace(lines[0])
			}
			if len(lines) >= 2 {
				ntpEnabled = strings.TrimSpace(lines[1]) == "yes"
			}
		}
		cancel()
	}
	if timezone == "" {
		timezone = time.Now().Location().String()
	}

	// Swap info
	sw, _ := mem.SwapMemory()
	if sw == nil {
		sw = &mem.SwapMemoryStat{}
	}
	swappiness := -1
	if b, err := os.ReadFile("/proc/sys/vm/swappiness"); err == nil {
		if v, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
			swappiness = v
		}
	}
	swapEntries := make([]map[string]any, 0)
	if f, err := os.Open("/proc/swaps"); err == nil {
		sc := bufio.NewScanner(f)
		first := true
		for sc.Scan() {
			if first {
				first = false
				continue
			}
			fields := strings.Fields(sc.Text())
			if len(fields) >= 5 {
				szKB, _ := strconv.ParseInt(fields[2], 10, 64)
				usedKB, _ := strconv.ParseInt(fields[3], 10, 64)
				prio, _ := strconv.Atoi(fields[4])
				swapEntries = append(swapEntries, map[string]any{
					"name":       fields[0],
					"type":       fields[1],
					"size_bytes": szKB * 1024,
					"used_bytes": usedKB * 1024,
					"priority":   prio,
				})
			}
		}
		_ = f.Close()
	}
	_, swapfileStatErr := os.Stat("/swapfile")

	// DNS servers
	dnsServers := make([]string, 0)
	if txt, ok := readTextWithSudo(DefaultToolsPaths.ResolvConf, nil); ok {
		for _, ln := range strings.Split(txt, "\n") {
			tr := strings.TrimSpace(ln)
			if strings.HasPrefix(tr, "nameserver ") {
				fields := strings.Fields(tr)
				if len(fields) >= 2 {
					dnsServers = append(dnsServers, fields[1])
				}
			}
		}
	}

	// /etc/hosts
	hostsPath := DefaultToolsPaths.HostsFile
	if runtime.GOOS == "windows" && hostsPath == "/etc/hosts" {
		hostsPath = filepath.Join(os.Getenv("SystemRoot"), "System32", "drivers", "etc", "hosts")
	}
	hostsContent, _ := readTextWithSudo(hostsPath, sudoCtx)

	return map[string]any{
		"can_write_system": ToolsPermissionFunc(sudoCtx),
		"hostname":         hostname,
		"timezone":         timezone,
		"ntp_enabled":      ntpEnabled,
		"local_time":       time.Now().Format("2006-01-02 15:04:05 MST"),
		"timezone_presets": []string{
			"Asia/Shanghai",
			"Asia/Hong_Kong",
			"Asia/Tokyo",
			"Asia/Singapore",
			"UTC",
			"America/New_York",
			"America/Los_Angeles",
			"Europe/London",
			"Europe/Berlin",
		},
		"swap": map[string]any{
			"total_bytes":     sw.Total,
			"used_bytes":      sw.Used,
			"free_bytes":      sw.Free,
			"percent":         roundTo(sw.UsedPercent, 1),
			"swappiness":      swappiness,
			"entries":         swapEntries,
			"swapfile_exists": swapfileStatErr == nil,
		},
		"dns_servers": dnsServers,
		"hosts": map[string]any{
			"path":    hostsPath,
			"content": hostsContent,
		},
	}
}

// UpdateSystemIdentity updates hostname, timezone, and/or NTP sync.
func UpdateSystemIdentity(hostname, timezone string, ntpEnabled *bool, sudoCtx *sudo.Context) (map[string]any, error) {
	if err := requireToolsSudo(sudoCtx); err != nil {
		return nil, err
	}
	if runtime.GOOS != "linux" {
		return nil, errors.New("主机名与时区修改仅支持 Linux 系统。")
	}

	changed := make([]string, 0)
	if h := strings.TrimSpace(hostname); h != "" {
		if !validHostnameRe.MatchString(h) {
			return nil, errors.New("主机名格式无效（仅允许字母、数字、连字符和点）。")
		}
		if hasCmd("hostnamectl") {
			res := sudo.RunPrivileged([]string{"hostnamectl", "set-hostname", h}, sudoCtx, "", nil, 10*time.Second)
			if res.ExitCode != 0 {
				return nil, errors.New(firstNonEmpty(res.Stderr, res.Stdout, "hostnamectl 设置失败"))
			}
		} else {
			if err := sudo.WritePrivilegedText("/etc/hostname", h+"\n", sudoCtx); err != nil {
				return nil, err
			}
			_ = sudo.RunPrivileged([]string{"hostname", h}, sudoCtx, "", nil, 5*time.Second)
		}
		changed = append(changed, "hostname="+h)
	}

	if tz := strings.TrimSpace(timezone); tz != "" {
		if !validTimezoneRe.MatchString(tz) || strings.Contains(tz, "..") {
			return nil, errors.New("时区名称格式无效。")
		}
		if hasCmd("timedatectl") {
			res := sudo.RunPrivileged([]string{"timedatectl", "set-timezone", tz}, sudoCtx, "", nil, 10*time.Second)
			if res.ExitCode != 0 {
				return nil, errors.New(firstNonEmpty(res.Stderr, res.Stdout, "timedatectl 设置时区失败"))
			}
		} else {
			return nil, errors.New("系统未安装 timedatectl。")
		}
		changed = append(changed, "timezone="+tz)
	}

	if ntpEnabled != nil {
		val := "false"
		if *ntpEnabled {
			val = "true"
		}
		if hasCmd("timedatectl") {
			res := sudo.RunPrivileged([]string{"timedatectl", "set-ntp", val}, sudoCtx, "", nil, 10*time.Second)
			if res.ExitCode != 0 {
				return nil, errors.New(firstNonEmpty(res.Stderr, res.Stdout, "timedatectl 设置 NTP 失败"))
			}
		}
		changed = append(changed, "ntp="+val)
	}

	return map[string]any{"ok": true, "changed": changed}, nil
}

// ManageSystemSwap creates/removes /swapfile or updates vm.swappiness.
func ManageSystemSwap(action string, sizeMB int, swappiness *int, persistFstab bool, sudoCtx *sudo.Context) (map[string]any, error) {
	if err := requireToolsSudo(sudoCtx); err != nil {
		return nil, err
	}
	if runtime.GOOS != "linux" {
		return nil, errors.New("Swap 管理仅支持 Linux 系统。")
	}

	switch strings.ToLower(strings.TrimSpace(action)) {
	case "swappiness":
		if swappiness == nil || *swappiness < 0 || *swappiness > 100 {
			return nil, errors.New("swappiness 取值范围为 0 - 100。")
		}
		res := sudo.RunPrivileged([]string{"sysctl", "-w", fmt.Sprintf("vm.swappiness=%d", *swappiness)}, sudoCtx, "", nil, 10*time.Second)
		if res.ExitCode != 0 {
			return nil, errors.New(firstNonEmpty(res.Stderr, res.Stdout, "sysctl 设置失败"))
		}
		_ = sudo.WritePrivilegedText(DefaultToolsPaths.SysctlSwapFile, fmt.Sprintf("# Managed by Star Panel\nvm.swappiness=%d\n", *swappiness), sudoCtx)
		return map[string]any{"ok": true, "swappiness": *swappiness}, nil

	case "create":
		if sizeMB < 128 || sizeMB > 65536 {
			return nil, errors.New("Swap 大小需在 128 MB 到 65536 MB 之间。")
		}
		swapPath := "/swapfile"
		// Turn off existing /swapfile if already active
		_ = sudo.RunPrivileged([]string{"swapoff", swapPath}, sudoCtx, "", nil, 15*time.Second)
		_ = sudo.UnlinkPrivileged(swapPath, sudoCtx)

		// Prefer fallocate, fall back to dd (e.g. btrfs/xfs edge cases)
		r := sudo.RunPrivileged([]string{"fallocate", "-l", fmt.Sprintf("%dM", sizeMB), swapPath}, sudoCtx, "", nil, 60*time.Second)
		if r.ExitCode != 0 {
			r = sudo.RunPrivileged([]string{"dd", "if=/dev/zero", "of=" + swapPath, "bs=1M", fmt.Sprintf("count=%d", sizeMB), "status=none"}, sudoCtx, "", nil, 120*time.Second)
			if r.ExitCode != 0 {
				return nil, errors.New(firstNonEmpty(r.Stderr, r.Stdout, "创建 /swapfile 失败"))
			}
		}
		if r2 := sudo.RunPrivileged([]string{"chmod", "600", swapPath}, sudoCtx, "", nil, 5*time.Second); r2.ExitCode != 0 {
			return nil, errors.New(firstNonEmpty(r2.Stderr, "chmod 600 失败"))
		}
		if r3 := sudo.RunPrivileged([]string{"mkswap", swapPath}, sudoCtx, "", nil, 30*time.Second); r3.ExitCode != 0 {
			return nil, errors.New(firstNonEmpty(r3.Stderr, r3.Stdout, "mkswap 失败"))
		}
		if r4 := sudo.RunPrivileged([]string{"swapon", swapPath}, sudoCtx, "", nil, 15*time.Second); r4.ExitCode != 0 {
			return nil, errors.New(firstNonEmpty(r4.Stderr, r4.Stdout, "swapon 失败"))
		}
		if persistFstab {
			if fstab, ok := readTextWithSudo("/etc/fstab", sudoCtx); ok && !strings.Contains(fstab, "/swapfile") {
				if fstab != "" && !strings.HasSuffix(fstab, "\n") {
					fstab += "\n"
				}
				fstab += "/swapfile none swap defaults 0 0\n"
				_ = sudo.WritePrivilegedText("/etc/fstab", fstab, sudoCtx)
			}
		}
		return map[string]any{"ok": true, "path": swapPath, "size_mb": sizeMB}, nil

	case "remove":
		swapPath := "/swapfile"
		_ = sudo.RunPrivileged([]string{"swapoff", swapPath}, sudoCtx, "", nil, 30*time.Second)
		if err := sudo.UnlinkPrivileged(swapPath, sudoCtx); err != nil {
			return nil, err
		}
		if fstab, ok := readTextWithSudo("/etc/fstab", sudoCtx); ok && strings.Contains(fstab, "/swapfile") {
			var kept []string
			for _, ln := range strings.Split(strings.ReplaceAll(fstab, "\r\n", "\n"), "\n") {
				if strings.HasPrefix(strings.TrimSpace(ln), "/swapfile ") || strings.HasPrefix(strings.TrimSpace(ln), "/swapfile\t") {
					continue
				}
				kept = append(kept, ln)
			}
			_ = sudo.WritePrivilegedText("/etc/fstab", strings.Join(kept, "\n"), sudoCtx)
		}
		return map[string]any{"ok": true, "removed": swapPath}, nil

	default:
		return nil, fmt.Errorf("不支持的 Swap 操作: %s", action)
	}
}

// SaveHostsFile backs up and writes /etc/hosts safely.
func SaveHostsFile(db *database.Database, content string, sudoCtx *sudo.Context) (map[string]any, error) {
	if err := requireToolsSudo(sudoCtx); err != nil {
		return nil, err
	}
	hostsPath := DefaultToolsPaths.HostsFile
	if runtime.GOOS == "windows" && hostsPath == "/etc/hosts" {
		hostsPath = filepath.Join(os.Getenv("SystemRoot"), "System32", "drivers", "etc", "hosts")
	}
	if old, ok := readTextWithSudo(hostsPath, sudoCtx); ok {
		bPath := filepath.Join(toolsBackupDir(db), "hosts.bak")
		if _, err := os.Stat(bPath); err != nil {
			_ = os.WriteFile(bPath, []byte(old), 0o600)
		}
	}
	norm := strings.ReplaceAll(content, "\r\n", "\n")
	if norm != "" && !strings.HasSuffix(norm, "\n") {
		norm += "\n"
	}
	if err := sudo.WritePrivilegedText(hostsPath, norm, sudoCtx); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "path": hostsPath}, nil
}
