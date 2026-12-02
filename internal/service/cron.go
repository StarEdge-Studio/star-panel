package service

import (
	"errors"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/staredge-studio/star-panel/internal/sudo"
)

const cronDisabledPrefix = "# [STAR-PANEL-DISABLED] "

var cronLineRe = regexp.MustCompile(`^(@(?:reboot|yearly|annually|monthly|weekly|daily|midnight|hourly)|(?:\S+\s+){4}\S+)\s+(.+)$`)

func readRawCrontab() (bool, []string, string) {
	if runtime.GOOS == "windows" {
		return false, nil, "当前主机未安装 crontab 命令（部分系统如 Arch 可仅使用 systemd Timers）。"
	}
	if _, err := exec.LookPath("crontab"); err != nil {
		return false, nil, "当前主机未安装 crontab 命令（部分系统如 Arch 可仅使用 systemd Timers）。"
	}
	res := sudo.RunPrivileged([]string{"crontab", "-l"}, nil, "", nil, 5*time.Second)
	if res.ExitCode != 0 {
		errTxt := strings.TrimSpace(res.Stderr)
		if strings.Contains(strings.ToLower(errTxt), "no crontab for") {
			return true, []string{}, ""
		}
		if errTxt == "" {
			errTxt = "Unable to read crontab"
		}
		return false, nil, errTxt
	}
	if res.Stdout == "" {
		return true, []string{}, ""
	}
	lines := strings.Split(strings.TrimRight(res.Stdout, "\n"), "\n")
	return true, lines, ""
}

func writeRawCrontab(lines []string) error {
	content := strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n"
	res := sudo.RunPrivileged([]string{"crontab", "-"}, nil, content, nil, 8*time.Second)
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = strings.TrimSpace(res.Stdout)
		}
		if msg == "" {
			msg = "Failed to update crontab"
		}
		return errors.New(msg)
	}
	return nil
}

func listSystemdTimers() []map[string]any {
	out := make([]map[string]any, 0)
	if runtime.GOOS != "linux" || !hasCmd("systemctl") {
		return out
	}
	res := sudo.RunPrivileged([]string{"systemctl", "list-timers", "--all", "--no-pager", "--no-legend"}, nil, "", nil, 8*time.Second)
	if res.ExitCode != 0 {
		return out
	}
	for _, ln := range strings.Split(res.Stdout, "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		parts := strings.Fields(ln)
		if len(parts) >= 2 {
			activates := parts[len(parts)-1]
			unit := parts[len(parts)-2]
			out = append(out, map[string]any{
				"unit":      unit,
				"activates": activates,
				"summary":   strings.Join(parts[:len(parts)-2], " "),
			})
		}
	}
	return out
}

func ListScheduledTasks() map[string]any {
	ok, lines, errMsg := readRawCrontab()
	timers := listSystemdTimers()
	if !ok {
		return map[string]any{
			"available":         len(timers) > 0,
			"crontab_available": false,
			"reason":            errMsg,
			"crontab":           []any{},
			"timers":            timers,
		}
	}

	jobs := make([]map[string]any, 0)
	pendingComment := ""
	for idx, raw := range lines {
		stripped := strings.TrimSpace(raw)
		if stripped == "" {
			pendingComment = ""
			continue
		}
		if strings.HasPrefix(stripped, cronDisabledPrefix) {
			inner := strings.TrimSpace(stripped[len(cronDisabledPrefix):])
			if m := cronLineRe.FindStringSubmatch(inner); len(m) == 3 {
				jobs = append(jobs, map[string]any{
					"id":         strconv.Itoa(idx),
					"line_index": idx,
					"schedule":   m[1],
					"command":    m[2],
					"comment":    pendingComment,
					"enabled":    false,
					"source":     "user",
				})
				pendingComment = ""
				continue
			}
		}
		if strings.HasPrefix(stripped, "#") {
			pendingComment = strings.TrimSpace(strings.TrimLeft(stripped, "# "))
			continue
		}
		if m := cronLineRe.FindStringSubmatch(stripped); len(m) == 3 {
			jobs = append(jobs, map[string]any{
				"id":         strconv.Itoa(idx),
				"line_index": idx,
				"schedule":   m[1],
				"command":    m[2],
				"comment":    pendingComment,
				"enabled":    true,
				"source":     "user",
			})
			pendingComment = ""
		}
	}

	return map[string]any{
		"available":         true,
		"crontab_available": true,
		"crontab":           jobs,
		"timers":            timers,
	}
}

func AddCronJob(schedule, command, comment string, enabled bool) (map[string]any, error) {
	ok, lines, errMsg := readRawCrontab()
	if !ok {
		return nil, errors.New(errMsg)
	}
	sched := strings.TrimSpace(schedule)
	cmd := strings.TrimSpace(command)
	if !cronLineRe.MatchString(sched + " " + cmd) {
		return nil, errors.New("Invalid cron expression (expected 5 fields like '0 3 * * *' or '@daily')")
	}
	if strings.TrimSpace(comment) != "" {
		lines = append(lines, "# "+strings.TrimSpace(comment))
	}
	entry := sched + " " + cmd
	if !enabled {
		entry = cronDisabledPrefix + entry
	}
	lines = append(lines, entry)
	if err := writeRawCrontab(lines); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func ToggleCronJob(lineIndex int) (map[string]any, error) {
	ok, lines, errMsg := readRawCrontab()
	if !ok {
		return nil, errors.New(errMsg)
	}
	if lineIndex < 0 || lineIndex >= len(lines) {
		return nil, errors.New("Cron job line index out of range")
	}
	cur := strings.TrimSpace(lines[lineIndex])
	if strings.HasPrefix(cur, cronDisabledPrefix) {
		lines[lineIndex] = cur[len(cronDisabledPrefix):]
	} else {
		lines[lineIndex] = cronDisabledPrefix + cur
	}
	if err := writeRawCrontab(lines); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func DeleteCronJob(lineIndex int) (map[string]any, error) {
	ok, lines, errMsg := readRawCrontab()
	if !ok {
		return nil, errors.New(errMsg)
	}
	if lineIndex < 0 || lineIndex >= len(lines) {
		return nil, errors.New("Cron job line index out of range")
	}
	lines = append(lines[:lineIndex], lines[lineIndex+1:]...)
	if err := writeRawCrontab(lines); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}
