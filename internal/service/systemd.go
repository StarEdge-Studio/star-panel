package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/staredge-studio/star-panel/internal/sudo"
)

var (
	validUnitRe           = regexp.MustCompile(`^[a-zA-Z0-9@_.:-]+$`)
	allowedSystemdActions = map[string]bool{
		"start": true, "stop": true, "restart": true, "reload": true,
		"enable": true, "disable": true, "mask": true, "unmask": true,
	}
)

func isSystemdAvailable() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	if _, err := exec.LookPath("systemctl"); err != nil {
		return false
	}
	_, err := os.Stat("/run/systemd/system")
	return err == nil
}

func systemdScopeArgs(scope string) []string {
	if scope == "user" {
		return []string{"--user"}
	}
	return nil
}

func effectiveSystemdSudo(scope string, sudoCtx *sudo.Context) *sudo.Context {
	if scope == "system" {
		return sudoCtx
	}
	return nil
}

func validateUnitName(unit string) (string, error) {
	u := strings.TrimSpace(unit)
	if u == "" || !validUnitRe.MatchString(u) || strings.Contains(u, "..") {
		return "", fmt.Errorf("Invalid systemd unit name: %s", unit)
	}
	return u, nil
}

func dropinOverridePath(unit, scope string) string {
	if scope == "user" {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, ".config", "systemd", "user", unit+".d", "99-star-panel.conf")
	}
	return filepath.Join("/etc/systemd/system", unit+".d", "99-star-panel.conf")
}

func ListSystemdUnits(scope, unitType, search string) map[string]any {
	if scope == "" {
		scope = "system"
	}
	if unitType == "" {
		unitType = "service"
	}
	if !isSystemdAvailable() {
		return map[string]any{
			"available": false,
			"scope":     scope,
			"reason":    "systemd 仅在以 systemd 启动的 Linux 主机上可用。",
			"units":     []any{},
		}
	}

	enabledMap := map[string]string{}
	ufArgs := append([]string{"systemctl"}, systemdScopeArgs(scope)...)
	ufArgs = append(ufArgs, "list-unit-files", "--no-pager", "--no-legend", "--plain")
	if unitType != "all" {
		ufArgs = append(ufArgs, "--type="+unitType)
	}
	if ufRes := sudo.RunPrivileged(ufArgs, nil, "", nil, 10*time.Second); ufRes.ExitCode == 0 {
		for _, ln := range strings.Split(ufRes.Stdout, "\n") {
			parts := strings.Fields(ln)
			if len(parts) >= 2 {
				enabledMap[parts[0]] = parts[1]
			}
		}
	}

	luArgs := append([]string{"systemctl"}, systemdScopeArgs(scope)...)
	luArgs = append(luArgs, "list-units", "--all", "--no-pager", "--no-legend", "--plain")
	if unitType != "all" {
		luArgs = append(luArgs, "--type="+unitType)
	}
	luRes := sudo.RunPrivileged(luArgs, nil, "", nil, 10*time.Second)
	if luRes.ExitCode != 0 {
		reason := strings.TrimSpace(luRes.Stderr)
		if reason == "" {
			reason = strings.TrimSpace(luRes.Stdout)
		}
		return map[string]any{"available": false, "scope": scope, "reason": reason, "units": []any{}}
	}

	units := make([]map[string]any, 0)
	seen := map[string]bool{}
	q := strings.ToLower(strings.TrimSpace(search))

	for _, ln := range strings.Split(luRes.Stdout, "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		fields := strings.Fields(ln)
		if len(fields) < 4 {
			continue
		}
		uname, loadSt, activeSt, subSt := fields[0], fields[1], fields[2], fields[3]
		desc := ""
		if len(fields) > 4 {
			desc = strings.Join(fields[4:], " ")
		}
		seen[uname] = true
		utype := "other"
		if idx := strings.LastIndex(uname, "."); idx >= 0 {
			utype = uname[idx+1:]
		}
		if q != "" && !strings.Contains(strings.ToLower(uname), q) && !strings.Contains(strings.ToLower(desc), q) {
			continue
		}
		en := enabledMap[uname]
		if en == "" {
			en = "static"
		}
		units = append(units, map[string]any{
			"unit":        uname,
			"unit_type":   utype,
			"load":        loadSt,
			"active":      activeSt,
			"sub":         subSt,
			"enabled":     en,
			"description": desc,
		})
	}

	for uname, state := range enabledMap {
		if seen[uname] || strings.Contains(uname, "@") {
			continue
		}
		utype := "other"
		if idx := strings.LastIndex(uname, "."); idx >= 0 {
			utype = uname[idx+1:]
		}
		if q != "" && !strings.Contains(strings.ToLower(uname), q) {
			continue
		}
		units = append(units, map[string]any{
			"unit":        uname,
			"unit_type":   utype,
			"load":        "unloaded",
			"active":      "inactive",
			"sub":         "dead",
			"enabled":     state,
			"description": "",
		})
	}

	prio := map[string]int{"failed": 0, "activating": 1, "active": 2, "reloading": 3, "deactivating": 4, "inactive": 5}
	sort.Slice(units, func(i, j int) bool {
		pi, ok1 := prio[strVal(units[i]["active"])]
		if !ok1 {
			pi = 9
		}
		pj, ok2 := prio[strVal(units[j]["active"])]
		if !ok2 {
			pj = 9
		}
		if pi != pj {
			return pi < pj
		}
		return strings.ToLower(strVal(units[i]["unit"])) < strings.ToLower(strVal(units[j]["unit"]))
	})

	return map[string]any{"available": true, "scope": scope, "units": units}
}

func GetSystemdUnitDetail(unit, scope string, sudoCtx *sudo.Context) (map[string]any, error) {
	uname, err := validateUnitName(unit)
	if err != nil {
		return nil, err
	}
	if !isSystemdAvailable() {
		return nil, errors.New("systemd is not available on this host")
	}
	effSudo := effectiveSystemdSudo(scope, sudoCtx)
	showArgs := append([]string{"systemctl"}, systemdScopeArgs(scope)...)
	showArgs = append(showArgs, "show", uname, "--no-pager", "-p",
		"Id,Description,LoadState,ActiveState,SubState,UnitFileState,MainPID,MemoryCurrent,CPUUsageNSec,ActiveEnterTimestamp,FragmentPath,DropInPaths,ExecStart,Result,User,WorkingDirectory")
	propsRes := sudo.RunPrivileged(showArgs, effSudo, "", nil, 8*time.Second)
	props := map[string]string{}
	for _, ln := range strings.Split(propsRes.Stdout, "\n") {
		if k, v, ok := strings.Cut(ln, "="); ok {
			props[k] = v
		}
	}

	catArgs := append([]string{"systemctl"}, systemdScopeArgs(scope)...)
	catArgs = append(catArgs, "cat", uname, "--no-pager")
	catRes := sudo.RunPrivileged(catArgs, effSudo, "", nil, 8*time.Second)
	unitFile := ""
	if catRes.ExitCode == 0 {
		unitFile = catRes.Stdout
	}

	dp := dropinOverridePath(uname, scope)
	dropinContent := ""
	if raw, err := os.ReadFile(dp); err == nil {
		dropinContent = string(raw)
	} else if os.IsPermission(err) && effSudo != nil && effSudo.NeedsSudoPrefix() {
		if r := sudo.RunPrivileged([]string{"cat", dp}, effSudo, "", nil, 5*time.Second); r.ExitCode == 0 {
			dropinContent = r.Stdout
		}
	}

	return map[string]any{
		"unit":           uname,
		"scope":          scope,
		"properties":     props,
		"unit_file":      unitFile,
		"dropin_path":    dp,
		"dropin_content": dropinContent,
	}, nil
}

func PerformSystemdUnitAction(unit, action, scope string, sudoCtx *sudo.Context) (map[string]any, error) {
	if !isSystemdAvailable() {
		return nil, errors.New("systemd is not available on this host")
	}
	effSudo := effectiveSystemdSudo(scope, sudoCtx)
	if action == "daemon-reload" {
		args := append([]string{"systemctl"}, systemdScopeArgs(scope)...)
		args = append(args, "daemon-reload")
		res := sudo.RunPrivileged(args, effSudo, "", nil, 15*time.Second)
		if res.ExitCode != 0 {
			return nil, errors.New(strings.TrimSpace(res.Stderr))
		}
		return map[string]any{"ok": true, "action": "daemon-reload"}, nil
	}

	uname, err := validateUnitName(unit)
	if err != nil {
		return nil, err
	}
	if !allowedSystemdActions[action] {
		return nil, fmt.Errorf("Unsupported systemd action: %s", action)
	}
	args := append([]string{"systemctl"}, systemdScopeArgs(scope)...)
	args = append(args, action, uname)
	res := sudo.RunPrivileged(args, effSudo, "", nil, 30*time.Second)
	if res.ExitCode != 0 {
		errTxt := strings.TrimSpace(res.Stderr)
		if errTxt == "" {
			errTxt = strings.TrimSpace(res.Stdout)
		}
		if errTxt == "" {
			errTxt = fmt.Sprintf("systemctl %s %s failed", action, uname)
		}
		low := strings.ToLower(errTxt)
		if strings.Contains(low, "authentication is required") || strings.Contains(low, "interactive authentication") || strings.Contains(low, "access denied") {
			errTxt += "（请先点击顶栏「sudo」按钮提权）"
		}
		return nil, errors.New(errTxt)
	}
	return map[string]any{"ok": true, "unit": uname, "action": action, "output": strings.TrimSpace(res.Stdout)}, nil
}

func SaveSystemdDropin(unit, content, scope string, sudoCtx *sudo.Context) (map[string]any, error) {
	uname, err := validateUnitName(unit)
	if err != nil {
		return nil, err
	}
	if !isSystemdAvailable() {
		return nil, errors.New("systemd is not available on this host")
	}
	effSudo := effectiveSystemdSudo(scope, sudoCtx)
	dp := dropinOverridePath(uname, scope)
	if strings.TrimSpace(content) == "" {
		if err := sudo.UnlinkPrivileged(dp, effSudo); err != nil {
			return nil, err
		}
	} else {
		if err := sudo.WritePrivilegedText(dp, content, effSudo); err != nil {
			return nil, err
		}
	}
	args := append([]string{"systemctl"}, systemdScopeArgs(scope)...)
	args = append(args, "daemon-reload")
	res := sudo.RunPrivileged(args, effSudo, "", nil, 15*time.Second)
	if res.ExitCode != 0 {
		return nil, errors.New(strings.TrimSpace(res.Stderr))
	}
	return map[string]any{"ok": true, "path": dp}, nil
}

func CreateCustomSystemdService(payload map[string]any, scope string, sudoCtx *sudo.Context) (map[string]any, error) {
	if !isSystemdAvailable() {
		return nil, errors.New("systemd is not available on this host")
	}
	rawName := strings.TrimSpace(strVal(payload["name"]))
	if !strings.HasSuffix(rawName, ".service") {
		rawName += ".service"
	}
	uname, err := validateUnitName(rawName)
	if err != nil {
		return nil, err
	}
	effSudo := effectiveSystemdSudo(scope, sudoCtx)
	baseDir := "/etc/systemd/system"
	if scope == "user" {
		home, _ := os.UserHomeDir()
		baseDir = filepath.Join(home, ".config", "systemd", "user")
	}
	unitPath := filepath.Join(baseDir, uname)
	if _, err := os.Stat(unitPath); err == nil && !boolVal(payload["overwrite"], false) {
		return nil, fmt.Errorf("Service unit already exists: %s", unitPath)
	}
	execStart := strings.TrimSpace(strVal(payload["exec_start"]))
	if execStart == "" {
		return nil, errors.New("ExecStart command is required")
	}
	desc := strings.TrimSpace(strVal(payload["description"]))
	if desc == "" {
		desc = uname
	}
	restart := strings.TrimSpace(strVal(payload["restart"]))
	if restart == "" {
		restart = "on-failure"
	}

	lines := []string{
		"# Created via Star Panel",
		"[Unit]",
		"Description=" + desc,
		"After=network-online.target",
		"Wants=network-online.target",
		"",
		"[Service]",
		"Type=simple",
		"ExecStart=" + execStart,
	}
	if wd := strings.TrimSpace(strVal(payload["working_directory"])); wd != "" {
		lines = append(lines, "WorkingDirectory="+wd)
	}
	if u := strings.TrimSpace(strVal(payload["user"])); u != "" && scope == "system" {
		lines = append(lines, "User="+u)
	}
	for _, e := range trimSlice(stringSliceVal(payload["environment"])) {
		lines = append(lines, fmt.Sprintf(`Environment="%s"`, e))
	}
	wantedBy := "multi-user.target"
	if scope == "user" {
		wantedBy = "default.target"
	}
	lines = append(lines,
		"Restart="+restart,
		"RestartSec=5",
		"",
		"[Install]",
		"WantedBy="+wantedBy,
		"",
	)
	if err := sudo.WritePrivilegedText(unitPath, strings.Join(lines, "\n"), effSudo); err != nil {
		return nil, err
	}
	args := append([]string{"systemctl"}, systemdScopeArgs(scope)...)
	args = append(args, "daemon-reload")
	res := sudo.RunPrivileged(args, effSudo, "", nil, 15*time.Second)
	if res.ExitCode != 0 {
		return nil, errors.New(strings.TrimSpace(res.Stderr))
	}
	return map[string]any{"ok": true, "unit": uname, "path": unitPath}, nil
}

func GetJournalLogs(unit, scope string, lines int, since, priority string, sudoCtx *sudo.Context) (map[string]any, error) {
	if !isSystemdAvailable() {
		return map[string]any{"available": false, "reason": "journalctl 仅在 Linux systemd 主机上可用。", "entries": []any{}}, nil
	}
	if _, err := exec.LookPath("journalctl"); err != nil {
		return map[string]any{"available": false, "reason": "journalctl 仅在 Linux systemd 主机上可用。", "entries": []any{}}, nil
	}
	if lines < 10 {
		lines = 10
	} else if lines > 1000 {
		lines = 1000
	}
	cmd := []string{"journalctl", "--no-pager", "-n", strconv.Itoa(lines), "-o", "json"}
	if scope == "user" {
		cmd = append(cmd, "--user")
	}
	if unit != "" {
		u, err := validateUnitName(unit)
		if err != nil {
			return nil, err
		}
		cmd = append(cmd, "-u", u)
	}
	if since != "" {
		cmd = append(cmd, "--since", since)
	}
	if priority != "" {
		cmd = append(cmd, "-p", priority)
	}

	res := sudo.RunPrivileged(cmd, effectiveSystemdSudo(scope, sudoCtx), "", nil, 12*time.Second)
	prioNames := map[string]string{"0": "emerg", "1": "alert", "2": "crit", "3": "err", "4": "warning", "5": "notice", "6": "info", "7": "debug"}
	entries := make([]map[string]any, 0)
	for _, ln := range strings.Split(res.Stdout, "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(ln), &obj) != nil {
			continue
		}
		usec, _ := strconv.ParseInt(strVal(obj["__REALTIME_TIMESTAMP"]), 10, 64)
		msg := ""
		switch mv := obj["MESSAGE"].(type) {
		case string:
			msg = mv
		case []any:
			b := make([]byte, 0, len(mv))
			for _, item := range mv {
				b = append(b, byte(intVal(item, 0)))
			}
			msg = string(b)
		default:
			msg = strVal(mv)
		}
		u := strVal(obj["_SYSTEMD_UNIT"])
		if u == "" {
			u = strVal(obj["SYSLOG_IDENTIFIER"])
		}
		p := prioNames[strVal(obj["PRIORITY"])]
		if p == "" {
			p = "info"
		}
		entries = append(entries, map[string]any{
			"ts":       float64(usec) / 1e6,
			"unit":     u,
			"priority": p,
			"pid":      strVal(obj["_PID"]),
			"message":  msg,
		})
	}
	return map[string]any{"available": true, "entries": entries}, nil
}

func StreamJournalCmd(ctx context.Context, unit, scope string, lines int, sudoCtx *sudo.Context) (*exec.Cmd, io.ReadCloser, error) {
	if !isSystemdAvailable() {
		return nil, nil, errors.New("journalctl is not available on this host")
	}
	if _, err := exec.LookPath("journalctl"); err != nil {
		return nil, nil, errors.New("journalctl is not available on this host")
	}
	cmd := []string{"journalctl", "-f", "-n", strconv.Itoa(lines), "-o", "short-iso"}
	if scope == "user" {
		cmd = append(cmd, "--user")
	}
	if unit != "" {
		u, err := validateUnitName(unit)
		if err != nil {
			return nil, nil, err
		}
		cmd = append(cmd, "-u", u)
	}
	return sudo.StartPrivilegedStream(ctx, cmd, effectiveSystemdSudo(scope, sudoCtx))
}
