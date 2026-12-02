package service

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/staredge-studio/star-panel/internal/sudo"
)

var (
	validPkgRe      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.+_:@-]{0,127}$`)
	aptUpgradableRe = regexp.MustCompile(`upgradable from:\s*([^\]]+)`)
)

func hasCmd(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// DetectDistroAndPM detects Linux distro family (arch/apt/rpm) and native package manager.
func DetectDistroAndPM() map[string]any {
	if runtime.GOOS != "linux" {
		return map[string]any{
			"supported":   false,
			"distro_id":   runtime.GOOS,
			"distro_name": detectOSPrettyName(),
			"family":      runtime.GOOS,
			"manager":     "none",
			"aur_helper":  "",
			"install_hints": map[string]string{
				"caddy":  "See https://caddyserver.com/docs/install",
				"podman": "See https://podman.io/docs/installation",
				"docker": "See https://docs.docker.com/get-docker/",
			},
		}
	}

	osInfo := map[string]string{}
	if raw, err := os.ReadFile("/etc/os-release"); err == nil {
		for _, ln := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(ln, "#") || !strings.Contains(ln, "=") {
				continue
			}
			k, v, _ := strings.Cut(ln, "=")
			osInfo[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"`)
		}
	}

	distroID := strings.ToLower(osInfo["ID"])
	if distroID == "" {
		distroID = "linux"
	}
	idLike := strings.ToLower(osInfo["ID_LIKE"])
	distroName := osInfo["PRETTY_NAME"]
	if distroName == "" {
		distroName = fmt.Sprintf("Linux (%s)", distroID)
	}

	manager := "none"
	family := "linux"
	aurHelper := ""

	isArch := hasCmd("pacman") || distroID == "arch" || distroID == "manjaro" || distroID == "endeavouros" || distroID == "cachyos" || distroID == "garuda" || strings.Contains(idLike, "arch")
	isApt := hasCmd("apt-get") || distroID == "debian" || distroID == "ubuntu" || distroID == "linuxmint" || distroID == "pop" || distroID == "kali" || distroID == "raspbian" || strings.Contains(idLike, "debian") || strings.Contains(idLike, "ubuntu")
	combined := distroID + " " + idLike
	isRPM := hasCmd("dnf") || hasCmd("yum") || hasCmd("zypper") ||
		strings.Contains(combined, "rhel") || strings.Contains(combined, "fedora") ||
		strings.Contains(combined, "centos") || strings.Contains(combined, "rocky") ||
		strings.Contains(combined, "almalinux") || strings.Contains(combined, "suse")

	switch {
	case isArch:
		family = "arch"
		if hasCmd("pacman") {
			manager = "pacman"
		}
		for _, h := range []string{"paru", "yay"} {
			if hasCmd(h) {
				aurHelper = h
				break
			}
		}
	case isApt:
		family = "apt"
		if hasCmd("apt-get") {
			manager = "apt"
		}
	case isRPM:
		family = "rpm"
		switch {
		case hasCmd("dnf"):
			manager = "dnf"
		case hasCmd("yum"):
			manager = "yum"
		case hasCmd("zypper"):
			manager = "zypper"
		}
	}

	rpmMgr := manager
	if rpmMgr == "none" {
		rpmMgr = "dnf"
	}
	rpmHints := map[string]string{
		"caddy":    fmt.Sprintf("sudo %s install -y caddy && sudo systemctl enable --now caddy", rpmMgr),
		"podman":   fmt.Sprintf("sudo %s install -y podman podman-compose && systemctl --user enable --now podman.socket", rpmMgr),
		"docker":   fmt.Sprintf("sudo %s install -y docker-ce docker-ce-cli containerd.io && sudo systemctl enable --now docker", rpmMgr),
		"firewall": fmt.Sprintf("sudo %s install -y firewalld && sudo systemctl enable --now firewalld", rpmMgr),
	}
	if manager == "zypper" {
		rpmHints["caddy"] = "sudo zypper install -y caddy && sudo systemctl enable --now caddy"
		rpmHints["podman"] = "sudo zypper install -y podman podman-compose && systemctl --user enable --now podman.socket"
		rpmHints["docker"] = "sudo zypper install -y docker docker-compose && sudo systemctl enable --now docker"
	}

	hintsByFamily := map[string]map[string]string{
		"arch": {
			"caddy":    "sudo pacman -S --needed caddy && sudo systemctl enable --now caddy",
			"podman":   "sudo pacman -S --needed podman podman-compose && systemctl --user enable --now podman.socket",
			"docker":   "sudo pacman -S --needed docker docker-compose && sudo systemctl enable --now docker",
			"firewall": "sudo pacman -S --needed ufw && sudo systemctl enable --now ufw",
		},
		"apt": {
			"caddy":    "sudo apt-get update && sudo apt-get install -y caddy && sudo systemctl enable --now caddy",
			"podman":   "sudo apt-get update && sudo apt-get install -y podman podman-compose && systemctl --user enable --now podman.socket",
			"docker":   "sudo apt-get update && sudo apt-get install -y docker.io docker-compose-v2 && sudo systemctl enable --now docker",
			"firewall": "sudo apt-get update && sudo apt-get install -y ufw",
		},
		"rpm": rpmHints,
	}
	hints := hintsByFamily[family]
	if hints == nil {
		hints = hintsByFamily["apt"]
	}

	return map[string]any{
		"supported":     manager != "none",
		"distro_id":     distroID,
		"distro_name":   distroName,
		"family":        family,
		"manager":       manager,
		"aur_helper":    aurHelper,
		"install_hints": hints,
	}
}

func validatePkgNames(names []string) ([]string, error) {
	out := make([]string, 0, len(names))
	for _, raw := range names {
		n := strings.TrimSpace(raw)
		if n == "" || !validPkgRe.MatchString(n) {
			return nil, fmt.Errorf("Invalid package name: %s", raw)
		}
		out = append(out, n)
	}
	if len(out) == 0 {
		return nil, errors.New("At least one package name is required")
	}
	return out, nil
}

func listUpdatesNative(mgr string) []map[string]string {
	updates := make([]map[string]string, 0)
	switch mgr {
	case "pacman":
		cmd := []string{"pacman", "-Qu"}
		if hasCmd("checkupdates") {
			cmd = []string{"checkupdates"}
		}
		res := sudo.RunPrivileged(cmd, nil, "", nil, 20*time.Second)
		for _, ln := range strings.Split(res.Stdout, "\n") {
			parts := strings.Fields(ln)
			if len(parts) >= 4 && parts[2] == "->" {
				updates = append(updates, map[string]string{"name": parts[0], "current_version": parts[1], "new_version": parts[3], "repo": "pacman"})
			}
		}
	case "apt":
		res := sudo.RunPrivileged([]string{"apt", "list", "--upgradable"}, nil, "", nil, 20*time.Second)
		for _, ln := range strings.Split(res.Stdout, "\n") {
			if !strings.Contains(ln, "/") || strings.HasPrefix(ln, "Listing") {
				continue
			}
			left, rest, _ := strings.Cut(ln, "/")
			tokens := strings.Fields(rest)
			repo := "apt"
			newVer := ""
			if len(tokens) > 0 {
				repo = tokens[0]
			}
			if len(tokens) > 1 {
				newVer = tokens[1]
			}
			oldVer := ""
			if m := aptUpgradableRe.FindStringSubmatch(ln); len(m) == 2 {
				oldVer = strings.TrimSpace(m[1])
			}
			updates = append(updates, map[string]string{"name": strings.TrimSpace(left), "current_version": oldVer, "new_version": newVer, "repo": repo})
		}
	case "dnf", "yum":
		res := sudo.RunPrivileged([]string{mgr, "check-update", "-q"}, nil, "", nil, 30*time.Second)
		if res.ExitCode == 0 || res.ExitCode == 100 {
			for _, ln := range strings.Split(res.Stdout, "\n") {
				ln = strings.TrimSpace(ln)
				if ln == "" || strings.HasPrefix(ln, "Obsoleting") || strings.HasPrefix(ln, "Security") {
					continue
				}
				parts := strings.Fields(ln)
				if len(parts) >= 3 && strings.Contains(parts[0], ".") {
					updates = append(updates, map[string]string{"name": parts[0], "current_version": "installed", "new_version": parts[1], "repo": parts[2]})
				}
			}
		}
	case "zypper":
		res := sudo.RunPrivileged([]string{"zypper", "--non-interactive", "list-updates"}, nil, "", nil, 30*time.Second)
		for _, ln := range strings.Split(res.Stdout, "\n") {
			if strings.Contains(ln, "|") && !strings.HasPrefix(ln, "S ") && !strings.HasPrefix(ln, "--") {
				cols := strings.Split(ln, "|")
				if len(cols) >= 5 && strings.TrimSpace(cols[0]) == "v" {
					updates = append(updates, map[string]string{
						"name":            strings.TrimSpace(cols[2]),
						"current_version": strings.TrimSpace(cols[3]),
						"new_version":     strings.TrimSpace(cols[4]),
						"repo":            strings.TrimSpace(cols[1]),
					})
				}
			}
		}
	}
	return updates
}

func listInstalledNative(mgr, search string, limit int) (int, []map[string]string) {
	items := make([]map[string]string, 0)
	q := strings.ToLower(strings.TrimSpace(search))
	total := 0

	switch mgr {
	case "pacman":
		res := sudo.RunPrivileged([]string{"pacman", "-Q"}, nil, "", nil, 15*time.Second)
		if res.ExitCode == 0 {
			lines := nonEmptyLines(res.Stdout)
			total = len(lines)
			for _, ln := range lines {
				parts := strings.Fields(ln)
				if len(parts) >= 2 {
					if q != "" && !strings.Contains(strings.ToLower(parts[0]), q) {
						continue
					}
					items = append(items, map[string]string{"name": parts[0], "version": parts[1], "description": ""})
					if len(items) >= limit {
						break
					}
				}
			}
		}
	case "apt":
		res := sudo.RunPrivileged([]string{"dpkg-query", "-W", "-f=${Package}\t${Version}\t${binary:Summary}\n"}, nil, "", nil, 15*time.Second)
		if res.ExitCode == 0 {
			lines := nonEmptyLines(res.Stdout)
			total = len(lines)
			for _, ln := range lines {
				parts := strings.SplitN(ln, "\t", 3)
				name := parts[0]
				ver, desc := "", ""
				if len(parts) > 1 {
					ver = parts[1]
				}
				if len(parts) > 2 {
					desc = parts[2]
				}
				if q != "" && !strings.Contains(strings.ToLower(name), q) && !strings.Contains(strings.ToLower(desc), q) {
					continue
				}
				items = append(items, map[string]string{"name": name, "version": ver, "description": desc})
				if len(items) >= limit {
					break
				}
			}
		}
	case "dnf", "yum", "zypper":
		res := sudo.RunPrivileged([]string{"rpm", "-qa", "--qf", "%{NAME}\t%{VERSION}-%{RELEASE}\t%{SUMMARY}\n"}, nil, "", nil, 15*time.Second)
		if res.ExitCode == 0 {
			lines := nonEmptyLines(res.Stdout)
			sort.Strings(lines)
			total = len(lines)
			for _, ln := range lines {
				parts := strings.SplitN(ln, "\t", 3)
				name := parts[0]
				ver, desc := "", ""
				if len(parts) > 1 {
					ver = parts[1]
				}
				if len(parts) > 2 {
					desc = parts[2]
				}
				if q != "" && !strings.Contains(strings.ToLower(name), q) && !strings.Contains(strings.ToLower(desc), q) {
					continue
				}
				items = append(items, map[string]string{"name": name, "version": ver, "description": desc})
				if len(items) >= limit {
					break
				}
			}
		}
	}
	return total, items
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, ln := range strings.Split(s, "\n") {
		if strings.TrimSpace(ln) != "" {
			out = append(out, ln)
		}
	}
	return out
}

func GetPackagesOverview(search string, includeUpdates bool) map[string]any {
	distro := DetectDistroAndPM()
	if !boolVal(distro["supported"], false) {
		return map[string]any{
			"available":       false,
			"distro":          distro,
			"reason":          "未在当前操作系统检测到原生 Linux 包管理器（pacman / apt / dnf / yum / zypper）。",
			"installed_count": 0,
			"updates":         []any{},
			"installed":       []any{},
		}
	}
	mgr := strVal(distro["manager"])
	total, installed := listInstalledNative(mgr, search, 120)
	updates := make([]map[string]string, 0)
	if includeUpdates {
		updates = listUpdatesNative(mgr)
	}
	return map[string]any{
		"available":       true,
		"distro":          distro,
		"installed_count": total,
		"updates":         updates,
		"installed":       installed,
	}
}

func SearchRepoPackages(query string) (map[string]any, error) {
	q := strings.TrimSpace(query)
	if len(q) < 2 {
		return nil, errors.New("Search query must be at least 2 characters")
	}
	distro := DetectDistroAndPM()
	if !boolVal(distro["supported"], false) {
		return nil, errors.New("No supported Linux package manager detected")
	}
	mgr := strVal(distro["manager"])
	results := make([]map[string]string, 0)

	switch mgr {
	case "pacman":
		res := sudo.RunPrivileged([]string{"pacman", "-Ss", q}, nil, "", nil, 20*time.Second)
		lines := strings.Split(res.Stdout, "\n")
		for i := 0; i < len(lines) && len(results) < 60; {
			hdr := lines[i]
			if !strings.HasPrefix(hdr, " ") && strings.Contains(hdr, "/") {
				repoPkg, rest, _ := strings.Cut(hdr, " ")
				repo, name, _ := strings.Cut(repoPkg, "/")
				ver := ""
				if fields := strings.Fields(rest); len(fields) > 0 {
					ver = fields[0]
				}
				desc := ""
				if i+1 < len(lines) && strings.HasPrefix(lines[i+1], " ") {
					desc = strings.TrimSpace(lines[i+1])
				}
				results = append(results, map[string]string{"name": name, "repo": repo, "version": ver, "description": desc})
				i += 2
			} else {
				i++
			}
		}
	case "apt":
		res := sudo.RunPrivileged([]string{"apt-cache", "search", q}, nil, "", nil, 20*time.Second)
		for _, ln := range strings.Split(res.Stdout, "\n") {
			if name, desc, ok := strings.Cut(ln, " - "); ok {
				results = append(results, map[string]string{"name": strings.TrimSpace(name), "repo": "apt", "version": "", "description": strings.TrimSpace(desc)})
				if len(results) >= 60 {
					break
				}
			}
		}
	case "dnf", "yum":
		res := sudo.RunPrivileged([]string{mgr, "search", "-q", q}, nil, "", nil, 25*time.Second)
		for _, ln := range strings.Split(res.Stdout, "\n") {
			if !strings.HasPrefix(ln, "=") {
				if name, desc, ok := strings.Cut(ln, " : "); ok {
					results = append(results, map[string]string{"name": strings.TrimSpace(name), "repo": mgr, "version": "", "description": strings.TrimSpace(desc)})
					if len(results) >= 60 {
						break
					}
				}
			}
		}
	case "zypper":
		res := sudo.RunPrivileged([]string{"zypper", "--non-interactive", "search", q}, nil, "", nil, 25*time.Second)
		for _, ln := range strings.Split(res.Stdout, "\n") {
			if strings.Contains(ln, "|") && !strings.HasPrefix(ln, "S ") && !strings.HasPrefix(ln, "--") {
				cols := strings.Split(ln, "|")
				if len(cols) >= 3 {
					results = append(results, map[string]string{"name": strings.TrimSpace(cols[1]), "repo": "zypper", "version": "", "description": strings.TrimSpace(cols[2])})
					if len(results) >= 60 {
						break
					}
				}
			}
		}
	}
	return map[string]any{"results": results}, nil
}

func RunPackageAction(action string, packages []string, sudoCtx *sudo.Context) (map[string]any, error) {
	distro := DetectDistroAndPM()
	if !boolVal(distro["supported"], false) {
		return nil, errors.New("No supported Linux package manager (pacman / apt / dnf / yum / zypper) detected on this host")
	}
	mgr := strVal(distro["manager"])
	var extraEnv map[string]string
	if mgr == "apt" {
		extraEnv = map[string]string{"DEBIAN_FRONTEND": "noninteractive"}
	}

	var cmd []string
	switch action {
	case "refresh":
		switch mgr {
		case "pacman":
			cmd = []string{"pacman", "-Sy", "--noconfirm"}
		case "apt":
			cmd = []string{"apt-get", "update"}
		case "dnf", "yum":
			cmd = []string{mgr, "makecache"}
		default:
			cmd = []string{"zypper", "--non-interactive", "refresh"}
		}
	case "install":
		pkgs, err := validatePkgNames(packages)
		if err != nil {
			return nil, err
		}
		switch mgr {
		case "pacman":
			cmd = append([]string{"pacman", "-S", "--noconfirm", "--needed"}, pkgs...)
		case "apt":
			cmd = append([]string{"apt-get", "install", "-y"}, pkgs...)
		case "dnf", "yum":
			cmd = append([]string{mgr, "install", "-y"}, pkgs...)
		default:
			cmd = append([]string{"zypper", "--non-interactive", "install"}, pkgs...)
		}
	case "remove":
		pkgs, err := validatePkgNames(packages)
		if err != nil {
			return nil, err
		}
		switch mgr {
		case "pacman":
			cmd = append([]string{"pacman", "-Rns", "--noconfirm"}, pkgs...)
		case "apt":
			cmd = append([]string{"apt-get", "remove", "-y"}, pkgs...)
		case "dnf", "yum":
			cmd = append([]string{mgr, "remove", "-y"}, pkgs...)
		default:
			cmd = append([]string{"zypper", "--non-interactive", "remove"}, pkgs...)
		}
	case "upgrade":
		var pkgs []string
		if len(packages) > 0 {
			var err error
			pkgs, err = validatePkgNames(packages)
			if err != nil {
				return nil, err
			}
		}
		switch mgr {
		case "pacman":
			cmd = append([]string{"pacman", "-Syu", "--noconfirm"}, pkgs...)
		case "apt":
			if len(pkgs) > 0 {
				cmd = append([]string{"apt-get", "install", "-y", "--only-upgrade"}, pkgs...)
			} else {
				cmd = []string{"apt-get", "upgrade", "-y"}
			}
		case "dnf", "yum":
			cmd = append([]string{mgr, "upgrade", "-y"}, pkgs...)
		default:
			cmd = append([]string{"zypper", "--non-interactive", "update"}, pkgs...)
		}
	case "clean":
		switch mgr {
		case "pacman":
			cmd = []string{"pacman", "-Sc", "--noconfirm"}
		case "apt":
			cmd = []string{"apt-get", "autoremove", "-y"}
		case "dnf", "yum":
			cmd = []string{mgr, "autoremove", "-y"}
		default:
			cmd = []string{"zypper", "--non-interactive", "clean"}
		}
	default:
		return nil, fmt.Errorf("Unsupported package action: %s", action)
	}

	res := sudo.RunPrivileged(cmd, sudoCtx, "", extraEnv, 300*time.Second)
	output := strings.TrimSpace(res.Stdout + "\n" + res.Stderr)
	if res.ExitCode != 0 {
		low := strings.ToLower(output)
		if strings.Contains(low, "cannot perform this operation unless you are root") || strings.Contains(low, "permission denied") || strings.Contains(low, "are you root") {
			output += "\n（请先点击顶栏「sudo」按钮提权后重试）"
		}
		if output == "" {
			output = fmt.Sprintf("Command failed with exit code %d", res.ExitCode)
		}
		return nil, errors.New(output)
	}
	if len(output) > 8000 {
		output = output[len(output)-8000:]
	}
	prefix := ""
	if sudoCtx != nil && sudoCtx.NeedsSudoPrefix() {
		prefix = "sudo "
	}
	return map[string]any{
		"ok":      true,
		"manager": mgr,
		"command": prefix + strings.Join(cmd, " "),
		"output":  output,
	}, nil
}
